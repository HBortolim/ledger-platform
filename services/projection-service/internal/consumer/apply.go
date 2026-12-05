package consumer

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/HBortolim/ledger-platform/services/projection-service/internal/domain"
	"github.com/HBortolim/ledger-platform/services/projection-service/internal/sequence"
)

// upsertOffset is for observability only: restarts resume from Kafka's committed group offsets.
func upsertOffset(ctx context.Context, tx pgx.Tx, group, topic string, partition int32, offset int64) error {
	_, err := tx.Exec(ctx, `
		INSERT INTO projection_db.projection_offsets (consumer_group, topic, partition, offset_committed, updated_at)
		VALUES ($1, $2, $3, $4, now())
		ON CONFLICT (consumer_group) DO UPDATE
		   SET topic = EXCLUDED.topic,
		       partition = EXCLUDED.partition,
		       offset_committed = EXCLUDED.offset_committed,
		       updated_at = now()`,
		group, topic, partition, offset,
	)
	if err != nil {
		return fmt.Errorf("upsert projection offset: %w", err)
	}
	return nil
}

type eventResult struct {
	Outcome     string // applied | parked | skipped
	NewlyParked int
	Touched     bool // pending_entries may have changed
}

// resolveSeq looks up the seq of a schemaVersion 1 event, which predates it, from the ledger.
// TODO: delete the lookup once no v1 event can remain within the topic's retention.
func resolveSeq(ctx context.Context, tx pgx.Tx, e entryEvent) (int64, error) {
	if e.Seq > 0 {
		return e.Seq, nil
	}
	var seq int64
	if err := tx.QueryRow(ctx,
		`SELECT seq FROM ledger_db.ledger_entries WHERE id = $1`, e.EntryID).Scan(&seq); err != nil {
		return 0, fmt.Errorf("look up seq of v1 entry %s: %w", e.EntryID, err)
	}
	return seq, nil
}

// applyEvent reports one outcome per event: "applied" if any entry applied (drained ones
// included), else "parked" if any was parked, else "skipped".
func applyEvent(ctx context.Context, pool *pgxpool.Pool, event ledgerPostedEvent, group, topic string, partition int32, offset int64) (eventResult, error) {
	dbtx, err := pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return eventResult{}, fmt.Errorf("begin tx: %w", err)
	}
	defer dbtx.Rollback(ctx) //nolint:errcheck

	var applied, newlyParked int
	touched := false
	for _, e := range event.Entries {
		seq, err := resolveSeq(ctx, dbtx, e)
		if err != nil {
			return eventResult{}, err
		}
		out, err := sequence.ApplyEntry(ctx, dbtx, e.AccountID, e.EntryID, seq, domain.SignedDelta(e.EntryType, e.Amount))
		if err != nil {
			return eventResult{}, err
		}
		applied += out.Applied
		if out.Parked {
			newlyParked++
		}
		if out.Parked || out.Applied > 1 {
			touched = true
		}
	}

	if err := upsertOffset(ctx, dbtx, group, topic, partition, offset); err != nil {
		return eventResult{}, err
	}

	if err := dbtx.Commit(ctx); err != nil {
		return eventResult{}, fmt.Errorf("commit projection apply: %w", err)
	}

	res := eventResult{NewlyParked: newlyParked, Touched: touched, Outcome: "skipped"}
	switch {
	case applied > 0:
		res.Outcome = "applied"
	case newlyParked > 0:
		res.Outcome = "parked"
	}
	return res, nil
}
