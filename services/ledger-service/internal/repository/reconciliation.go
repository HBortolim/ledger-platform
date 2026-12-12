package repository

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/HBortolim/ledger-platform/services/ledger-service/internal/domain"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shopspring/decimal"
)

// Advisory keys share one namespace across the whole database: any new advisory lock needs
// a different key.
const reconciliationLockKey int64 = 0x6C656467_0006

type ReconciliationRepository struct{ pool *pgxpool.Pool }

func NewReconciliationRepository(pool *pgxpool.Pool) *ReconciliationRepository {
	return &ReconciliationRepository{pool: pool}
}

func (r *ReconciliationRepository) UnbalancedTransactions(ctx context.Context, window time.Duration, limit int) (domain.InvariantFindings, error) {
	unbalancedTransactionsSQL := `
		SELECT id, net::text, entry_count, COUNT(*) OVER () AS total
		FROM (
				SELECT t.id, t.created_at,
					COALESCE(SUM(CASE WHEN e.entry_type = 'CREDIT' THEN e.amount ELSE -e.amount END), 0) AS net,
					COUNT(e.id) AS entry_count
				FROM ledger_db.ledger_transactions t
				LEFT JOIN ledger_db.ledger_entries e ON e.transaction_id = t.id
				WHERE t.created_at >= now() - make_interval(secs => $1)
				GROUP BY t.id, t.created_at
			) x
		WHERE net <> 0 OR entry_count = 0
		ORDER BY created_at, id
		LIMIT $2
	`

	rows, err := r.pool.Query(ctx, unbalancedTransactionsSQL, window.Seconds(), limit)
	if err != nil {
		return domain.InvariantFindings{}, fmt.Errorf("query unbalanced transactions: %w", err)
	}
	defer rows.Close()

	var out domain.InvariantFindings
	for rows.Next() {
		var (
			id                uuid.UUID
			netTxt            string
			entryCount, total int
		)
		if err := rows.Scan(&id, &netTxt, &entryCount, &total); err != nil {
			return domain.InvariantFindings{}, fmt.Errorf("scan unbalanced transaction: %w", err)
		}

		net, err := decimal.NewFromString(netTxt)
		if err != nil {
			return domain.InvariantFindings{}, fmt.Errorf("parse net amount: %w", err)
		}
		out.Total = total
		out.Sample = append(out.Sample, domain.UnbalancedTransaction{TransactionID: id, Net: net, EntryCount: entryCount})
	}
	if err := rows.Err(); err != nil {
		return domain.InvariantFindings{}, fmt.Errorf("iterate rows: %w", err)
	}
	return out, nil

}

func (r *ReconciliationRepository) ProjectionDrift(ctx context.Context, grace time.Duration, limit int) (domain.DriftFindings, error) {
	driftedSQL := `
		SELECT wallet_id, kind, COALESCE(projected, 0)::text, COALESCE(actual, 0)::text, COUNT(*) OVER () AS total
		FROM (
				SELECT COALESCE(b.wallet_id, e.account_id) AS wallet_id,
					b.balance          AS projected,
					e.ledger_balance   AS actual,
					e.newest_entry_at  AS newest_entry_at,
					CASE WHEN b.wallet_id IS NULL THEN 'PROJECTION_MISSING'
							WHEN e.account_id IS NULL THEN 'PROJECTION_ORPHAN'
							ELSE 'MISMATCH' END AS kind
				FROM projection_db.wallet_balances b
				FULL OUTER JOIN (
						SELECT account_id,
							SUM(CASE WHEN entry_type = 'CREDIT' THEN amount ELSE -amount END) AS ledger_balance,
							MAX(created_at) AS newest_entry_at
						FROM ledger_db.ledger_entries
						GROUP BY account_id
				) e ON e.account_id = b.wallet_id
			) d
		WHERE COALESCE(projected, 0) <> COALESCE(actual, 0)
		AND (newest_entry_at IS NULL OR newest_entry_at < now() - make_interval(secs => $1))
		ORDER BY wallet_id
		LIMIT $2

	`
	rows, err := r.pool.Query(ctx, driftedSQL, grace.Seconds(), limit)
	if err != nil {
		return domain.DriftFindings{}, fmt.Errorf("query projection drift: %w", err)
	}
	defer rows.Close()

	var out domain.DriftFindings
	for rows.Next() {
		var (
			walletID                uuid.UUID
			kindStr                 string
			projectedTxt, actualTxt string
			total                   int
		)
		if err := rows.Scan(&walletID, &kindStr, &projectedTxt, &actualTxt, &total); err != nil {
			return domain.DriftFindings{}, fmt.Errorf("scan projection drift: %w", err)
		}

		projected, err := decimal.NewFromString(projectedTxt)
		if err != nil {
			return domain.DriftFindings{}, fmt.Errorf("parse projected amount: %w", err)
		}
		actual, err := decimal.NewFromString(actualTxt)
		if err != nil {
			return domain.DriftFindings{}, fmt.Errorf("parse actual amount: %w", err)
		}
		out.Total = total
		out.Sample = append(out.Sample, domain.ProjectionDrift{WalletID: walletID, Kind: domain.DriftKind(kindStr), Projected: projected, Actual: actual})
	}
	if err := rows.Err(); err != nil {
		return domain.DriftFindings{}, fmt.Errorf("iterate rows: %w", err)
	}
	return out, nil
}

func (r *ReconciliationRepository) MoneySupply(ctx context.Context) (domain.MoneySupply, error) {
	var ledgerTxt, cachedTxt string
	err := r.pool.QueryRow(ctx, `SELECT (SELECT COALESCE(SUM(CASE WHEN entry_type = 'CREDIT' THEN amount ELSE -amount END), 0)
          FROM ledger_db.ledger_entries)::text,
       (SELECT COALESCE(SUM(balance), 0) FROM ledger_db.account_balances_locked)::text`).Scan(&ledgerTxt, &cachedTxt)

	if err != nil {
		return domain.MoneySupply{}, fmt.Errorf("query money supply: %w", err)
	}
	ledgerTotal, err := decimal.NewFromString(ledgerTxt)
	if err != nil {
		return domain.MoneySupply{}, fmt.Errorf("parse ledger total: %w", err)
	}
	cachedTotal, err := decimal.NewFromString(cachedTxt)
	if err != nil {
		return domain.MoneySupply{}, fmt.Errorf("parse cached total: %w", err)
	}
	return domain.MoneySupply{LedgerTotal: ledgerTotal, CachedTotal: cachedTotal}, nil
}

// BelowMinimum lists accounts whose cached balance is under their floor. A NULL minimum (the
// system account) has no floor and never matches.
func (r *ReconciliationRepository) BelowMinimum(ctx context.Context, limit int) (domain.BelowMinimumFindings, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT account_id, balance::text, min_balance::text, COUNT(*) OVER () AS total
		FROM ledger_db.account_balances_locked
		WHERE balance < min_balance
		ORDER BY account_id
		LIMIT $1`, limit)
	if err != nil {
		return domain.BelowMinimumFindings{}, fmt.Errorf("query below minimum: %w", err)
	}
	defer rows.Close()

	var out domain.BelowMinimumFindings
	for rows.Next() {
		var (
			id                 uuid.UUID
			balanceTxt, minTxt string
			total              int
		)
		if err := rows.Scan(&id, &balanceTxt, &minTxt, &total); err != nil {
			return domain.BelowMinimumFindings{}, fmt.Errorf("scan below minimum: %w", err)
		}
		balance, err := decimal.NewFromString(balanceTxt)
		if err != nil {
			return domain.BelowMinimumFindings{}, fmt.Errorf("parse balance: %w", err)
		}
		minimum, err := decimal.NewFromString(minTxt)
		if err != nil {
			return domain.BelowMinimumFindings{}, fmt.Errorf("parse minimum: %w", err)
		}
		out.Total = total
		out.Sample = append(out.Sample, domain.BelowMinimum{AccountID: id, Balance: balance, Minimum: minimum})
	}
	if err := rows.Err(); err != nil {
		return domain.BelowMinimumFindings{}, fmt.Errorf("iterate rows: %w", err)
	}
	return out, nil
}

// CaptureMismatches compares each capture transaction with the hold that produced it. The card
// debit is the ledger's side of the capture; the hold's captured_amount is the hold's side.
func (r *ReconciliationRepository) CaptureMismatches(ctx context.Context, limit int) (domain.CaptureFindings, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT kind, hold_id, transaction_id, hold_captured::text, ledger_amount::text, COUNT(*) OVER () AS total
		FROM (
			SELECT CASE WHEN h.id IS NULL THEN 'CAPTURE_WITHOUT_HOLD'
			            WHEN t.id IS NULL THEN 'HOLD_WITHOUT_CAPTURE'
			            ELSE 'AMOUNT_MISMATCH' END AS kind,
			       h.id AS hold_id,
			       COALESCE(t.id, '00000000-0000-0000-0000-000000000000') AS transaction_id,
			       COALESCE(h.captured_amount, 0) AS hold_captured,
			       COALESCE(d.amount, 0) AS ledger_amount,
			       COALESCE(t.created_at, h.created_at) AS at
			FROM ledger_db.holds h
			FULL OUTER JOIN (
				SELECT id, created_at FROM ledger_db.ledger_transactions WHERE type = 'CARD_CAPTURE'
			) t ON t.id = h.captured_transaction_id
			LEFT JOIN (
				SELECT transaction_id, SUM(amount) AS amount
				FROM ledger_db.ledger_entries WHERE entry_type = 'DEBIT'
				GROUP BY transaction_id
			) d ON d.transaction_id = t.id
			WHERE (h.id IS NULL OR h.status = 'CAPTURED') AND
			      (h.id IS NULL OR t.id IS NULL OR h.captured_amount <> COALESCE(d.amount, 0))
		) x
		ORDER BY at, hold_id, transaction_id
		LIMIT $1`, limit)
	if err != nil {
		return domain.CaptureFindings{}, fmt.Errorf("query capture mismatches: %w", err)
	}
	defer rows.Close()

	var out domain.CaptureFindings
	for rows.Next() {
		var (
			kind               string
			holdID             *uuid.UUID
			txID               uuid.UUID
			heldTxt, ledgerTxt string
			total              int
		)
		if err := rows.Scan(&kind, &holdID, &txID, &heldTxt, &ledgerTxt, &total); err != nil {
			return domain.CaptureFindings{}, fmt.Errorf("scan capture mismatch: %w", err)
		}
		held, err := decimal.NewFromString(heldTxt)
		if err != nil {
			return domain.CaptureFindings{}, fmt.Errorf("parse captured amount: %w", err)
		}
		ledger, err := decimal.NewFromString(ledgerTxt)
		if err != nil {
			return domain.CaptureFindings{}, fmt.Errorf("parse ledger amount: %w", err)
		}
		out.Total = total
		out.Sample = append(out.Sample, domain.CaptureMismatch{
			Kind: domain.CaptureMismatchKind(kind), HoldID: holdID, TransactionID: txID,
			HoldCaptured: held, LedgerAmount: ledger,
		})
	}
	if err := rows.Err(); err != nil {
		return domain.CaptureFindings{}, fmt.Errorf("iterate rows: %w", err)
	}
	return out, nil
}

// AcquirePassLock: when acquired, the caller MUST call release exactly once; otherwise release
// is nil. The lock is session-level, so it pins one connection until released.
func (r *ReconciliationRepository) AcquirePassLock(ctx context.Context) (release func(), acquired bool, err error) {
	conn, err := r.pool.Acquire(ctx)
	if err != nil {
		return nil, false, fmt.Errorf("acquire connection: %w", err)
	}

	var got bool
	if err := conn.QueryRow(ctx, "SELECT pg_try_advisory_lock($1)", reconciliationLockKey).Scan(&got); err != nil {
		conn.Release()
		return nil, false, fmt.Errorf("try advisory lock: %w", err)
	}
	if !got {
		conn.Release()
		return nil, false, nil
	}

	release = func() {
		// WithoutCancel: the unlock must still run after PassTimeout or an aborted request.
		unlockCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()

		var ok bool
		if err := conn.QueryRow(unlockCtx, "SELECT pg_advisory_unlock($1)", reconciliationLockKey).Scan(&ok); err != nil || !ok {
			// Never return a still-locked connection to the pool: ending the session drops the lock.
			slog.Error("advisory unlock failed; closing the connection", slog.Any("error", err))
			_ = conn.Hijack().Close(context.Background())
			return
		}
		conn.Release()
	}
	return release, true, nil
}
