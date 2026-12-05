package consumer

import (
	"context"
	"log/slog"
	"time"

	"github.com/google/uuid"

	"github.com/HBortolim/ledger-platform/services/projection-service/internal/metrics"
)

// maxStuckWalletsLogged keeps a mass loss from flooding the log; the gauge has the true count.
const maxStuckWalletsLogged = 20

// refreshPendingGauge is best-effort: a failure must never affect the apply path.
func (c *LedgerPostedConsumer) refreshPendingGauge(ctx context.Context) {
	var n int64
	if err := c.pool.QueryRow(ctx, `SELECT count(*) FROM projection_db.pending_entries`).Scan(&n); err != nil {
		slog.WarnContext(ctx, "projection consumer: cannot read pending entry count", slog.Any("error", err))
		return
	}
	metrics.PendingEntries.Set(float64(n))
}

// reportPendingLoop has its own ticker because PollFetches blocks on an idle topic, which is
// exactly when an unfilled gap must still be reported.
func (c *LedgerPostedConsumer) reportPendingLoop(ctx context.Context) {
	ticker := time.NewTicker(min(10*time.Second, c.alertAfter))
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			c.ReportPending(ctx)
		}
	}
}

// ReportPending only reports a stuck gap; the recovery is a rebuild.
func (c *LedgerPostedConsumer) ReportPending(ctx context.Context) {
	c.refreshPendingGauge(ctx)

	rows, err := c.pool.Query(ctx, `
		SELECT p.wallet_id, w.last_seq + 1 AS missing_seq, count(*) AS parked, min(p.parked_at) AS oldest
		  FROM projection_db.pending_entries p
		  JOIN projection_db.wallet_balances w ON w.wallet_id = p.wallet_id
		 WHERE p.parked_at < now() - make_interval(secs => $1)
		 GROUP BY p.wallet_id, w.last_seq
		 ORDER BY min(p.parked_at)
		 LIMIT $2`, c.alertAfter.Seconds(), maxStuckWalletsLogged)
	if err != nil {
		slog.WarnContext(ctx, "projection consumer: cannot check for stuck pending entries", slog.Any("error", err))
		return
	}
	defer rows.Close()
	for rows.Next() {
		var (
			wallet      uuid.UUID
			missingSeq  int64
			parked      int
			oldestSince time.Time
		)
		if err := rows.Scan(&wallet, &missingSeq, &parked, &oldestSince); err != nil {
			slog.WarnContext(ctx, "projection consumer: cannot read stuck pending entries", slog.Any("error", err))
			return
		}
		slog.ErrorContext(ctx, "projection gap did not fill: an entry is missing; rebuild the wallet",
			slog.String("wallet_id", wallet.String()),
			slog.Int64("missing_seq", missingSeq),
			slog.Int("parked_entries", parked),
			slog.Time("oldest_parked_at", oldestSince),
			slog.Duration("alert_after", c.alertAfter))
	}
}
