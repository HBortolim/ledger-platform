package repository

import (
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/HBortolim/ledger-platform/services/ledger-service/internal/domain"
)

func TestCheckAvailableBalance_SystemAccountExemptFromOverdraftCheck(t *testing.T) {
	systemAccountID := uuid.New()

	amount, err := domain.NewMoney("500.00")
	if err != nil {
		t.Fatalf("domain.NewMoney() = error %v, want nil", err)
	}
	entries := []domain.LedgerEntry{
		{AccountID: systemAccountID, EntryType: domain.Debit, Amount: amount},
	}
	balances := map[uuid.UUID]lockedAccount{systemAccountID: {accountType: domain.AccountSystem}}

	if err := checkAvailableBalance(entries, balances); err != nil {
		t.Errorf("checkAvailableBalance() = error %v, want nil (system account must be exempt)", err)
	}
}

func TestCheckAvailableBalance_NormalAccountStillRejectsOverdraft(t *testing.T) {
	normalAccountID := uuid.New()

	amount, err := domain.NewMoney("500.00")
	if err != nil {
		t.Fatalf("domain.NewMoney() = error %v, want nil", err)
	}
	entries := []domain.LedgerEntry{
		{AccountID: normalAccountID, EntryType: domain.Debit, Amount: amount},
	}
	balances := map[uuid.UUID]lockedAccount{normalAccountID: walletWith(0)}

	err = checkAvailableBalance(entries, balances)
	var insufficient domain.ErrInsufficientFunds
	if !errors.As(err, &insufficient) {
		t.Fatalf("checkAvailableBalance() = %v, want ErrInsufficientFunds", err)
	}
	if insufficient.AccountID != normalAccountID {
		t.Errorf("ErrInsufficientFunds.AccountID = %s, want %s", insufficient.AccountID, normalAccountID)
	}
}
