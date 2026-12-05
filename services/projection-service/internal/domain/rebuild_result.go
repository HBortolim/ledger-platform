package domain

import (
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
)

type RebuildResult struct {
	WalletID       uuid.UUID
	Balance        decimal.Decimal
	EntriesApplied int
	RebuiltAt      time.Time
}
