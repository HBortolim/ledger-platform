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
