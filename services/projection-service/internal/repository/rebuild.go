package repository

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shopspring/decimal"

	"github.com/HBortolim/ledger-platform/services/projection-service/internal/domain"
	"github.com/HBortolim/ledger-platform/services/projection-service/internal/sequence"
)

type RebuildRepository struct {
	pool *pgxpool.Pool
}

func NewRebuildRepository(pool *pgxpool.Pool) *RebuildRepository {
	return &RebuildRepository{pool: pool}
}

func (r *RebuildRepository) Rebuild(ctx context.Context, walletID uuid.UUID) (domain.RebuildResult, error) {
	tx, err := r.pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return domain.RebuildResult{}, fmt.Errorf("begin rebuild tx: %w", err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck

	// Lock before reading the ledger: a concurrent apply then waits for our watermark and only
	// applies what our read did not cover.
	if _, err := sequence.LockWallet(ctx, tx, walletID); err != nil {
		return domain.RebuildResult{}, err
	}

	rows, err := tx.Query(ctx, `
		SELECT id, entry_type, amount::text, seq
		  FROM ledger_db.ledger_entries
		 WHERE account_id = $1
		 ORDER BY seq`,
		walletID)
	if err != nil {
		return domain.RebuildResult{}, fmt.Errorf("read ledger entries for wallet %s: %w", walletID, err)
	}
	defer rows.Close()

	var balanceTxt string
	balance := decimal.Zero
	applied := 0
	var lastEntryID *uuid.UUID
	var lastSeq int64
	for rows.Next() {
		var (
			entryID   uuid.UUID
			entryType string
			amountTxt string
			seq       int64
		)
		if err := rows.Scan(&entryID, &entryType, &amountTxt, &seq); err != nil {
			return domain.RebuildResult{}, fmt.Errorf("scan ledger entry for wallet %s: %w", walletID, err)
		}
		amount, err := decimal.NewFromString(amountTxt)
		if err != nil {
			return domain.RebuildResult{}, fmt.Errorf("parse amount %q of entry %s: %w", amountTxt, entryID, err)
		}
		balance = balance.Add(domain.SignedDelta(entryType, amount))
		applied++
		lastEntryID = &entryID
		lastSeq = seq
	}
	if err := rows.Err(); err != nil {
		return domain.RebuildResult{}, fmt.Errorf("iterate ledger entries for wallet %s: %w", walletID, err)
	}
	rows.Close()

	var rebuiltAt time.Time
	if err := tx.QueryRow(ctx, `
		UPDATE projection_db.wallet_balances
		   SET balance = $2::numeric,
		       last_entry_id = $3,
		       last_seq = $4,
		       last_applied_at = now(), updated_at = now()
		 WHERE wallet_id = $1
		RETURNING updated_at`,
		walletID, balance.StringFixed(2), lastEntryID, lastSeq,
	).Scan(&rebuiltAt); err != nil {
		return domain.RebuildResult{}, fmt.Errorf("write rebuilt balance for wallet %s: %w", walletID, err)
	}

	// Parked entries at or below the watermark are covered by the replay.
	if _, err := tx.Exec(ctx,
		`DELETE FROM projection_db.pending_entries WHERE wallet_id = $1 AND seq <= $2`,
		walletID, lastSeq); err != nil {
		return domain.RebuildResult{}, fmt.Errorf("discard covered parked entries of wallet %s: %w", walletID, err)
	}
	drained, err := sequence.Drain(ctx, tx, walletID, lastSeq)
	if err != nil {
		return domain.RebuildResult{}, err
	}
	if drained > 0 {
		if err := tx.QueryRow(ctx,
			`SELECT balance::text, updated_at FROM projection_db.wallet_balances WHERE wallet_id = $1`,
			walletID).Scan(&balanceTxt, &rebuiltAt); err != nil {
			return domain.RebuildResult{}, fmt.Errorf("re-read rebuilt balance of wallet %s: %w", walletID, err)
		}
		if balance, err = decimal.NewFromString(balanceTxt); err != nil {
			return domain.RebuildResult{}, fmt.Errorf("parse rebuilt balance %q: %w", balanceTxt, err)
		}
		applied += drained
	}

	if err := tx.Commit(ctx); err != nil {
		return domain.RebuildResult{}, fmt.Errorf("commit rebuild of wallet %s: %w", walletID, err)
	}

	return domain.RebuildResult{
		WalletID:       walletID,
		Balance:        balance,
		EntriesApplied: applied,
		RebuiltAt:      rebuiltAt,
	}, nil
}
