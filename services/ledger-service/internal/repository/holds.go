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
	if h.CardAccountID == h.MerchantAccountID {
		return domain.Hold{}, false, domain.ErrAccountNotFound
	}
	dbtx, err := r.pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return domain.Hold{}, false, fmt.Errorf("begin tx: %w", err)
	}
	defer dbtx.Rollback(ctx) //nolint:errcheck

	locked, err := lockAccounts(ctx, dbtx, sortedUUIDs([]uuid.UUID{h.CardAccountID, h.MerchantAccountID}))
	if err != nil {
		return domain.Hold{}, false, err
	}

	if existing, found, err := replayOrConflict(ctx, dbtx, h); err != nil || found {
		return existing, false, err
	}

	card, merchant := locked[h.CardAccountID], locked[h.MerchantAccountID]
	if card.accountType != domain.AccountCard || merchant.accountType != domain.AccountMerchant {
		return domain.Hold{}, false, domain.ErrAccountNotFound
	}

	// Under the card's row lock no other authorization, capture or void on this card can run, so
	// what the next two checks read cannot change before commit.
	if err := checkAvailableCredit(ctx, dbtx, card.account(h.CardAccountID), h.Amount.Decimal()); err != nil {
		return domain.Hold{}, false, err
	}
	if err := checkHoldDailyCap(ctx, dbtx, h.CardAccountID, h.Amount.Decimal(), r.dailyCap); err != nil {
		return domain.Hold{}, false, err
	}

	stored, err := insertHold(ctx, dbtx, h, ttl)
	if err != nil {
		return domain.Hold{}, false, err
	}
	if err := dbtx.Commit(ctx); err != nil {
		return domain.Hold{}, false, fmt.Errorf("commit: %w", err)
	}
	return stored, true, nil
}

// replayOrConflict looks the hold id up. found=true with a nil error is an identical replay;
// the same id with another card, merchant or amount is ErrHoldConflict.
func replayOrConflict(ctx context.Context, tx pgx.Tx, h domain.Hold) (existing domain.Hold, found bool, err error) {
	existing, err = scanHold(tx.QueryRow(ctx, `SELECT `+holdColumns+` FROM ledger_db.holds WHERE id = $1`, h.ID))
	if errors.Is(err, domain.ErrHoldNotFound) {
		return domain.Hold{}, false, nil
	}
	if err != nil {
		return domain.Hold{}, false, err
	}
	if existing.CardAccountID != h.CardAccountID || existing.MerchantAccountID != h.MerchantAccountID ||
		!existing.Amount.Decimal().Equal(h.Amount.Decimal()) {
		return domain.Hold{}, false, domain.ErrHoldConflict
	}
	return existing, true, nil
}

// checkAvailableCredit compares the amount with balance - minimum - active holds.
func checkAvailableCredit(ctx context.Context, tx pgx.Tx, card domain.Account, amount decimal.Decimal) error {
	held, err := activeHeld(ctx, tx, card.ID)
	if err != nil {
		return err
	}
	card.Held = held
	if available, _ := card.Available(); amount.GreaterThan(available) {
		return domain.ErrInsufficientCredit{AccountID: card.ID}
	}
	return nil
}

// checkHoldDailyCap counts what the card spent today, plus what it reserved today, plus this hold.
func checkHoldDailyCap(ctx context.Context, tx pgx.Tx, cardID uuid.UUID, amount, dailyCap decimal.Decimal) error {
	spent, err := todaysDebitTotal(ctx, tx, cardID)
	if err != nil {
		return err
	}
	reserved, err := todaysActiveHolds(ctx, tx, cardID)
	if err != nil {
		return err
	}
	if attempted := spent.Add(reserved).Add(amount); attempted.GreaterThan(dailyCap) {
		return domain.ErrDailyCapExceeded{AccountID: cardID, Limit: dailyCap, Attempted: attempted}
	}
	return nil
}

// todaysActiveHolds is the sum of live holds created today (a hold from an earlier day is not
// counted against today's cap).
func todaysActiveHolds(ctx context.Context, tx pgx.Tx, cardID uuid.UUID) (decimal.Decimal, error) {
	var s string
	err := tx.QueryRow(ctx,
		`SELECT COALESCE(SUM(amount), 0)::text FROM ledger_db.holds
		  WHERE card_account_id = $1 AND status = 'ACTIVE' AND expires_at > clock_timestamp()
		    AND created_at >= date_trunc('day', now())`,
		cardID).Scan(&s)
	if err != nil {
		return decimal.Zero, fmt.Errorf("sum today's holds: %w", err)
	}
	d, err := decimal.NewFromString(s)
	if err != nil {
		return decimal.Zero, fmt.Errorf("parse today's holds: %w", err)
	}
	return d, nil
}

func insertHold(ctx context.Context, tx pgx.Tx, h domain.Hold, ttl time.Duration) (domain.Hold, error) {
	return scanHold(tx.QueryRow(ctx,
		`INSERT INTO ledger_db.holds(id, card_account_id, merchant_account_id, amount, expires_at)
		 VALUES ($1, $2, $3, $4::numeric, clock_timestamp() + $5 * interval '1 second')
		 RETURNING `+holdColumns,
		h.ID, h.CardAccountID, h.MerchantAccountID, h.Amount.String(), ttl.Seconds()))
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

// Capture turns an active hold into a posted transaction: debit the card, credit the merchant,
// for up to the hold's amount. One capture per hold: the rest of the reservation is released.
// It is idempotent on txID: the same id with the same amount returns created=false; the same id
// with another amount, or already used by anything but this hold's capture, is ErrHoldConflict.
//
// No credit-limit or daily-cap check: the hold reserved the credit and passed the cap when it was authorized.
func (r *PostingRepository) Capture(ctx context.Context, holdID, txID uuid.UUID, amount domain.Money) (created bool, err error) {
	// The card and merchant never change, so reading them before the locks is safe; the status is re-read after.
	probe, err := r.GetHold(ctx, holdID)
	if err != nil {
		return false, err
	}

	dbtx, err := r.pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return false, fmt.Errorf("begin tx: %w", err)
	}
	defer dbtx.Rollback(ctx) //nolint:errcheck

	locked, err := lockAccounts(ctx, dbtx, sortedUUIDs([]uuid.UUID{probe.CardAccountID, probe.MerchantAccountID}))
	if err != nil {
		return false, err
	}
	// After the lock, so expiry is judged at the moment nothing else can touch the card.
	h, err := scanHold(dbtx.QueryRow(ctx, `SELECT `+holdColumns+` FROM ledger_db.holds WHERE id = $1`, holdID))
	if err != nil {
		return false, err
	}

	if replay, err := captureReplay(ctx, dbtx, h, txID, amount); err != nil || replay {
		return false, err
	}
	if err := checkCapturable(h, amount); err != nil {
		return false, err
	}

	tx := domain.LedgerTransaction{
		ID:   txID,
		Type: domain.TransactionCardCapture,
		Entries: []domain.LedgerEntry{
			{ID: uuid.New(), TransactionID: txID, AccountID: h.CardAccountID, EntryType: domain.Debit, Amount: amount},
			{ID: uuid.New(), TransactionID: txID, AccountID: h.MerchantAccountID, EntryType: domain.Credit, Amount: amount},
		},
	}
	if err := writePosting(ctx, dbtx, tx, locked); err != nil {
		return false, err
	}
	if _, err := dbtx.Exec(ctx,
		`UPDATE ledger_db.holds
		    SET status = 'CAPTURED', captured_amount = $2::numeric, captured_transaction_id = $3
		  WHERE id = $1`,
		holdID, amount.String(), txID); err != nil {
		return false, fmt.Errorf("mark hold captured: %w", err)
	}
	if err := dbtx.Commit(ctx); err != nil {
		return false, fmt.Errorf("commit: %w", err)
	}
	return true, nil
}

// captureReplay reports whether txID is this hold's own capture, for the same amount. A
// transaction id that exists for anything else, or for another amount, is ErrHoldConflict.
func captureReplay(ctx context.Context, tx pgx.Tx, h domain.Hold, txID uuid.UUID, amount domain.Money) (bool, error) {
	if h.CapturedTransactionID != nil && *h.CapturedTransactionID == txID {
		if !h.CapturedAmount.Equal(amount.Decimal()) {
			return false, domain.ErrHoldConflict
		}
		return true, nil
	}
	var exists bool
	if err := tx.QueryRow(ctx,
		`SELECT EXISTS (SELECT 1 FROM ledger_db.ledger_transactions WHERE id = $1)`, txID).Scan(&exists); err != nil {
		return false, fmt.Errorf("check transaction id: %w", err)
	}
	if exists {
		return false, domain.ErrHoldConflict
	}
	return false, nil
}

func checkCapturable(h domain.Hold, amount domain.Money) error {
	switch h.Status {
	case domain.HoldExpired:
		return domain.ErrHoldExpired
	case domain.HoldActive:
	default:
		return domain.ErrHoldNotActive
	}
	if amount.GreaterThan(h.Amount) {
		return domain.ErrCaptureExceedsHold
	}
	return nil
}
