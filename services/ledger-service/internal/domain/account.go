package domain

import (
	"github.com/google/uuid"
	"github.com/shopspring/decimal"
)

type AccountType string

const (
	AccountWallet   AccountType = "WALLET"
	AccountCard     AccountType = "CARD"
	AccountMerchant AccountType = "MERCHANT"
	AccountSystem   AccountType = "SYSTEM"
)

// Account is a ledger account as stored under its row lock. MinBalance is the lowest balance a
// debit may leave behind; nil means no floor (the system funding account, ADR-0008).
type Account struct {
	ID         uuid.UUID
	Type       AccountType
	Balance    decimal.Decimal
	MinBalance *decimal.Decimal
	Held       decimal.Decimal
}

// CanDebit reports whether debiting amount leaves the balance at or above the minimum.
func (a Account) CanDebit(amount decimal.Decimal) bool {
	if a.MinBalance == nil {
		return true
	}
	return a.Balance.Sub(amount).GreaterThanOrEqual(*a.MinBalance)
}

// Available is balance - minimum - held. ok is false when the account has no minimum.
func (a Account) Available() (available decimal.Decimal, ok bool) {
	if a.MinBalance == nil {
		return decimal.Zero, false
	}
	return a.Balance.Sub(*a.MinBalance).Sub(a.Held), true
}
