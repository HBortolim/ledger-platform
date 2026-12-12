package domain

import (
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
)

type HoldStatus string

const (
	HoldActive   HoldStatus = "ACTIVE"
	HoldCaptured HoldStatus = "CAPTURED"
	HoldVoided   HoldStatus = "VOIDED"
	// HoldExpired is derived for display (ACTIVE past expires_at); it is never stored.
	HoldExpired HoldStatus = "EXPIRED"
)

type Hold struct {
	ID                    uuid.UUID
	CardAccountID         uuid.UUID
	MerchantAccountID     uuid.UUID
	Amount                Money
	CapturedAmount        decimal.Decimal
	Status                HoldStatus
	CapturedTransactionID *uuid.UUID
	ExpiresAt             time.Time
	CreatedAt             time.Time
}
