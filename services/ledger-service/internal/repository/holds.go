package repository

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"github.com/HBortolim/ledger-platform/services/ledger-service/internal/domain"
)

// A hold is active only while ACTIVE and unexpired. clock_timestamp(), not now(): now() is the
// transaction's start, which is wrong once the transaction has waited on a row lock.
const holdStatusSQL = `CASE WHEN status = 'ACTIVE' AND expires_at <= clock_timestamp() THEN 'EXPIRED' ELSE status END`

const holdColumns = `id, card_account_id, merchant_account_id, amount::text, captured_amount::text,
	` + holdStatusSQL + `, captured_transaction_id, expires_at, created_at`

type queryRower interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// activeHeld is the credit reserved by a card's live holds. Call it after the card row is locked
// when the answer must still hold at commit.
func activeHeld(ctx context.Context, q queryRower, accountID uuid.UUID) (decimal.Decimal, error) {
	var s string
	err := q.QueryRow(ctx,
		`SELECT COALESCE(SUM(amount), 0)::text
		   FROM ledger_db.holds
		  WHERE card_account_id = $1
		    AND status = 'ACTIVE'
		    AND expires_at > clock_timestamp()`,
		accountID,
	).Scan(&s)
	if err != nil {
		return decimal.Zero, fmt.Errorf("sum active holds for %s: %w", accountID, err)
	}
	d, err := decimal.NewFromString(s)
	if err != nil {
		return decimal.Zero, fmt.Errorf("parse active holds for %s: %w", accountID, err)
	}
	return d, nil
}

func scanHold(row pgx.Row) (domain.Hold, error) {
	var (
		h                    domain.Hold
		amountStr, capturedS string
		status               string
	)
	err := row.Scan(&h.ID, &h.CardAccountID, &h.MerchantAccountID, &amountStr, &capturedS,
		&status, &h.CapturedTransactionID, &h.ExpiresAt, &h.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Hold{}, domain.ErrHoldNotFound
	}
	if err != nil {
		return domain.Hold{}, fmt.Errorf("scan hold: %w", err)
	}
	if h.Amount, err = domain.NewMoney(amountStr); err != nil {
		return domain.Hold{}, fmt.Errorf("parse hold amount %q: %w", amountStr, err)
	}
	if h.CapturedAmount, err = decimal.NewFromString(capturedS); err != nil {
		return domain.Hold{}, fmt.Errorf("parse captured amount %q: %w", capturedS, err)
	}
	h.Status = domain.HoldStatus(status)
	return h, nil
}

func (r *PostingRepository) GetHold(ctx context.Context, holdID uuid.UUID) (domain.Hold, error) {
	return scanHold(r.pool.QueryRow(ctx, `SELECT `+holdColumns+` FROM ledger_db.holds WHERE id = $1`, holdID))
}

// Authorize reserves credit on a card for a merchant. It is idempotent on the hold id: the same
// id with the same card, merchant and amount returns the original hold (created=false); the same
// id with anything else is ErrHoldConflict.
func (r *PostingRepository) Authorize(ctx context.Context, h domain.Hold, ttl time.Duration) (hold domain.Hold, created bool, err error) {
	dbtx, err := r.pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return domain.Hold{}, false, fmt.Errorf("begin tx: %w", err)
	}
	defer dbtx.Rollback(ctx) //nolint:errcheck

	ids := []uuid.UUID{h.CardAccountID, h.MerchantAccountID}
	if h.CardAccountID == h.MerchantAccountID {
		return domain.Hold{}, false, domain.ErrAccountNotFound
	}
	sorted := sortedUUIDs(ids)
	locked, err := lockAccounts(ctx, dbtx, sorted)
	if err != nil {
		return domain.Hold{}, false, err
	}

	existing, err := scanHold(dbtx.QueryRow(ctx, `SELECT `+holdColumns+` FROM ledger_db.holds WHERE id = $1`, h.ID))
	switch {
	case err == nil:
		if existing.CardAccountID != h.CardAccountID || existing.MerchantAccountID != h.MerchantAccountID ||
			!existing.Amount.Decimal().Equal(h.Amount.Decimal()) {
			return domain.Hold{}, false, domain.ErrHoldConflict
		}
		return existing, false, nil
	case !errors.Is(err, domain.ErrHoldNotFound):
		return domain.Hold{}, false, err
	}

	card, merchant := locked[h.CardAccountID], locked[h.MerchantAccountID]
	if card.accountType != domain.AccountCard || merchant.accountType != domain.AccountMerchant {
		return domain.Hold{}, false, domain.ErrAccountNotFound
	}

	// Under the card's row lock no other authorization, capture or void on this card can run, so
	// the reservation sum cannot change before commit.
	held, err := activeHeld(ctx, dbtx, h.CardAccountID)
	if err != nil {
		return domain.Hold{}, false, err
	}
	account := card.account(h.CardAccountID)
	account.Held = held
	available, _ := account.Available()
	amount := h.Amount.Decimal()
	if amount.GreaterThan(available) {
		return domain.Hold{}, false, domain.ErrInsufficientCredit{AccountID: h.CardAccountID}
	}

	// The cap counts what the card spent today plus what it reserved today, plus this hold.
	spent, err := todaysDebitTotal(ctx, dbtx, h.CardAccountID)
	if err != nil {
		return domain.Hold{}, false, err
	}
	var reservedStr string
	if err := dbtx.QueryRow(ctx,
		`SELECT COALESCE(SUM(amount), 0)::text FROM ledger_db.holds
		  WHERE card_account_id = $1 AND status = 'ACTIVE' AND expires_at > clock_timestamp()
		    AND created_at >= date_trunc('day', now())`,
		h.CardAccountID).Scan(&reservedStr); err != nil {
		return domain.Hold{}, false, fmt.Errorf("sum today's holds: %w", err)
	}
	reserved, err := decimal.NewFromString(reservedStr)
	if err != nil {
		return domain.Hold{}, false, fmt.Errorf("parse today's holds: %w", err)
	}
	if attempted := spent.Add(reserved).Add(amount); attempted.GreaterThan(r.dailyCap) {
		return domain.Hold{}, false, domain.ErrDailyCapExceeded{AccountID: h.CardAccountID, Limit: r.dailyCap, Attempted: attempted}
	}

	stored, err := scanHold(dbtx.QueryRow(ctx,
		`INSERT INTO ledger_db.holds(id, card_account_id, merchant_account_id, amount, expires_at)
		 VALUES ($1, $2, $3, $4::numeric, clock_timestamp() + $5 * interval '1 second')
		 RETURNING `+holdColumns,
		h.ID, h.CardAccountID, h.MerchantAccountID, h.Amount.String(), ttl.Seconds()))
	if err != nil {
		return domain.Hold{}, false, err
	}
	if err := dbtx.Commit(ctx); err != nil {
		return domain.Hold{}, false, fmt.Errorf("commit: %w", err)
	}
	return stored, true, nil
}

// Void releases a hold's reservation. Voiding twice, or after expiry, succeeds and changes nothing.
func (r *PostingRepository) Void(ctx context.Context, holdID uuid.UUID) (domain.Hold, error) {
	// The card id never changes, so reading it before the lock is safe; the status is re-read after.
	probe, err := r.GetHold(ctx, holdID)
	if err != nil {
		return domain.Hold{}, err
	}

	dbtx, err := r.pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return domain.Hold{}, fmt.Errorf("begin tx: %w", err)
	}
	defer dbtx.Rollback(ctx) //nolint:errcheck

	if _, err := lockAccounts(ctx, dbtx, []uuid.UUID{probe.CardAccountID}); err != nil {
		return domain.Hold{}, err
	}
	h, err := scanHold(dbtx.QueryRow(ctx, `SELECT `+holdColumns+` FROM ledger_db.holds WHERE id = $1`, holdID))
	if err != nil {
		return domain.Hold{}, err
	}
	switch h.Status {
	case domain.HoldVoided, domain.HoldExpired:
		return h, nil
	case domain.HoldCaptured:
		return domain.Hold{}, domain.ErrHoldNotActive
	}
	h, err = scanHold(dbtx.QueryRow(ctx,
		`UPDATE ledger_db.holds SET status = 'VOIDED' WHERE id = $1 RETURNING `+holdColumns, holdID))
	if err != nil {
		return domain.Hold{}, err
	}
	if err := dbtx.Commit(ctx); err != nil {
		return domain.Hold{}, fmt.Errorf("commit: %w", err)
	}
	return h, nil
}
