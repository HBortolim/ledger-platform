package domain

import (
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
)

var ErrNotFound = errors.New("not found")

type ErrInsufficientFunds struct {
	AccountID uuid.UUID
}

func (e ErrInsufficientFunds) Error() string {
	return fmt.Sprintf("insufficient funds for account %s", e.AccountID)
}

type ErrDuplicateTransaction struct {
	ID uuid.UUID
}

func (e ErrDuplicateTransaction) Error() string {
	return fmt.Sprintf("transaction %s already exists", e.ID)
}

type ErrDailyCapExceeded struct {
	AccountID uuid.UUID
	Limit     decimal.Decimal
	Attempted decimal.Decimal
}

func (e ErrDailyCapExceeded) Error() string {
	return fmt.Sprintf("daily transfer cap exceeded for account %s: attempted %s, limit %s", e.AccountID, e.Attempted, e.Limit)
}

type ErrUnbalanced struct {
	Message string
}

func (e ErrUnbalanced) Error() string { return e.Message }

type ErrInvalidAmount struct {
	Reason string
}

func (e ErrInvalidAmount) Error() string {
	return fmt.Sprintf("invalid amount: %s", e.Reason)
}

// ErrReconciliationInProgress is a refusal, not a failure of the job.
type ErrReconciliationInProgress struct{}

func (ErrReconciliationInProgress) Error() string { return "a reconciliation pass is already running" }

var (
	ErrAccountNotFound = errors.New("account not found")
	// ErrAccountConflict: the id exists with another type or minimum balance.
	ErrAccountConflict = errors.New("account already exists with a different type or limit")
)

// ErrCardAccountNotPostable: card accounts move only through holds, captures and refunds.
type ErrCardAccountNotPostable struct {
	AccountID uuid.UUID
}

func (e ErrCardAccountNotPostable) Error() string {
	return fmt.Sprintf("account %s is a card account and cannot be used in a posting", e.AccountID)
}

var (
	ErrHoldNotFound = errors.New("hold not found")
	// ErrHoldConflict: the hold id (or a later capture's transaction id) was used before with
	// different details. Never a silent success.
	ErrHoldConflict  = errors.New("hold id already used with different details")
	ErrHoldNotActive = errors.New("hold is not active")
	ErrHoldExpired   = errors.New("hold has expired")
	// ErrCaptureExceedsHold: a capture may take up to the hold's amount, never more.
	ErrCaptureExceedsHold = errors.New("capture exceeds the hold amount")
)

// ErrInsufficientCredit: the card's available credit (balance - minimum - active holds) is below the amount.
type ErrInsufficientCredit struct {
	AccountID uuid.UUID
}

func (e ErrInsufficientCredit) Error() string {
	return fmt.Sprintf("insufficient credit on card account %s", e.AccountID)
}

var (
	// ErrNotACapture: the id given as the capture to refund is unknown or is not a CARD_CAPTURE.
	ErrNotACapture = errors.New("transaction is not a card capture")
	// ErrRefundExceedsCapture: refunds of one capture add up to at most what was captured.
	ErrRefundExceedsCapture = errors.New("refund exceeds the captured amount")
)
