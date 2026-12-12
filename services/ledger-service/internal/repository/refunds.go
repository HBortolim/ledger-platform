package repository

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"github.com/HBortolim/ledger-platform/services/ledger-service/internal/domain"
)

// capturePosting is what a refund needs to know about the capture it reverses.
type capturePosting struct {
	cardID     uuid.UUID
	merchantID uuid.UUID
	amount     decimal.Decimal
}

// Refund returns up to the captured amount to the card, in one or more refunds: debit the
// merchant, credit the card, linked to the capture by reverses_transaction_id. It is idempotent
// on txID: the same id for the same capture and amount returns created=false; the same id for
// anything else is ErrHoldConflict.
func (r *PostingRepository) Refund(ctx context.Context, txID, captureTxID uuid.UUID, amount domain.Money) (created bool, err error) {
	// A capture is immutable, so reading it before the locks is safe.
	capture, err := r.readCapture(ctx, captureTxID)
	if err != nil {
		return false, err
	}

	dbtx, err := r.pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return false, fmt.Errorf("begin tx: %w", err)
	}
	defer dbtx.Rollback(ctx) //nolint:errcheck

	locked, err := lockAccounts(ctx, dbtx, sortedUUIDs([]uuid.UUID{capture.cardID, capture.merchantID}))
	if err != nil {
		return false, err
	}

	// Before the amount check: a retry of a refund that already succeeded must not be told it exceeds the capture.
	if replay, err := refundReplay(ctx, dbtx, txID, captureTxID, capture, amount); err != nil || replay {
		return false, err
	}
	if err := checkRefundable(ctx, dbtx, captureTxID, capture, amount); err != nil {
		return false, err
	}
	if !locked[capture.merchantID].account(capture.merchantID).CanDebit(amount.Decimal()) {
		return false, domain.ErrInsufficientFunds{AccountID: capture.merchantID}
	}

	tx := domain.LedgerTransaction{
		ID:                    txID,
		Type:                  domain.TransactionCardRefund,
		ReversesTransactionID: &captureTxID,
		Entries: []domain.LedgerEntry{
			{ID: uuid.New(), TransactionID: txID, AccountID: capture.merchantID, EntryType: domain.Debit, Amount: amount},
			{ID: uuid.New(), TransactionID: txID, AccountID: capture.cardID, EntryType: domain.Credit, Amount: amount},
		},
	}
	if err := writePosting(ctx, dbtx, tx, locked); err != nil {
		return false, err
	}
	if err := dbtx.Commit(ctx); err != nil {
		return false, fmt.Errorf("commit: %w", err)
	}
	return true, nil
}

// readCapture returns the card, merchant and amount of a CARD_CAPTURE, or ErrNotACapture.
func (r *PostingRepository) readCapture(ctx context.Context, captureTxID uuid.UUID) (capturePosting, error) {
	tx, err := r.GetTransactionByID(ctx, captureTxID)
	if errors.Is(err, domain.ErrNotFound) {
		return capturePosting{}, domain.ErrNotACapture
	}
	if err != nil {
		return capturePosting{}, err
	}
	if tx.Type != domain.TransactionCardCapture || len(tx.Entries) != 2 {
		return capturePosting{}, domain.ErrNotACapture
	}
	var c capturePosting
	for _, e := range tx.Entries {
		switch e.EntryType {
		case domain.Debit:
			c.cardID, c.amount = e.AccountID, e.Amount.Decimal()
		case domain.Credit:
			c.merchantID = e.AccountID
		}
	}
	return c, nil
}

// refundReplay reports whether txID is already a refund of this capture for this amount. A
// transaction id that exists for anything else is ErrHoldConflict.
func refundReplay(ctx context.Context, tx pgx.Tx, txID, captureTxID uuid.UUID, capture capturePosting, amount domain.Money) (bool, error) {
	var (
		typ      string
		reverses *uuid.UUID
		credited string
	)
	err := tx.QueryRow(ctx,
		`SELECT t.type, t.reverses_transaction_id,
		        COALESCE((SELECT SUM(e.amount) FROM ledger_db.ledger_entries e
		                   WHERE e.transaction_id = t.id AND e.account_id = $2 AND e.entry_type = 'CREDIT'), 0)::text
		   FROM ledger_db.ledger_transactions t
		  WHERE t.id = $1`,
		txID, capture.cardID).Scan(&typ, &reverses, &credited)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("look up refund id: %w", err)
	}
	same, err := decimal.NewFromString(credited)
	if err != nil {
		return false, fmt.Errorf("parse refund amount %q: %w", credited, err)
	}
	if typ != string(domain.TransactionCardRefund) || reverses == nil || *reverses != captureTxID || !same.Equal(amount.Decimal()) {
		return false, domain.ErrHoldConflict
	}
	return true, nil
}

// checkRefundable sums the capture's earlier refunds. Under the card's row lock no other refund
// of it can commit, so the sum cannot change before this one does.
func checkRefundable(ctx context.Context, tx pgx.Tx, captureTxID uuid.UUID, capture capturePosting, amount domain.Money) error {
	var s string
	err := tx.QueryRow(ctx,
		`SELECT COALESCE(SUM(e.amount), 0)::text
		   FROM ledger_db.ledger_transactions t
		   JOIN ledger_db.ledger_entries e ON e.transaction_id = t.id
		  WHERE t.type = 'CARD_REFUND' AND t.reverses_transaction_id = $1
		    AND e.account_id = $2 AND e.entry_type = 'CREDIT'`,
		captureTxID, capture.cardID).Scan(&s)
	if err != nil {
		return fmt.Errorf("sum earlier refunds: %w", err)
	}
	refunded, err := decimal.NewFromString(s)
	if err != nil {
		return fmt.Errorf("parse earlier refunds %q: %w", s, err)
	}
	if refunded.Add(amount.Decimal()).GreaterThan(capture.amount) {
		return domain.ErrRefundExceedsCapture
	}
	return nil
}
