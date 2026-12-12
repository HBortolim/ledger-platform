package service

import (
	"context"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"github.com/HBortolim/ledger-platform/services/ledger-service/internal/domain"
)

type CardRepository interface {
	CreateAccount(ctx context.Context, id uuid.UUID, t domain.AccountType, min decimal.Decimal) (bool, error)
	GetAccount(ctx context.Context, id uuid.UUID) (domain.Account, error)
}

// CardService is the home of the card routes: accounts now, holds, captures and refunds later.
type CardService struct {
	repo CardRepository
}

func NewCardService(repo CardRepository) *CardService {
	return &CardService{repo: repo}
}

type CreateAccountInput struct {
	AccountID   uuid.UUID
	Type        domain.AccountType // CARD or MERCHANT
	CreditLimit string             // CARD only
}

// CreateAccount returns created=false when an identical account already exists.
func (s *CardService) CreateAccount(ctx context.Context, in CreateAccountInput) (created bool, err error) {
	min := decimal.Zero
	switch in.Type {
	case domain.AccountCard:
		limit, err := domain.NewMoney(in.CreditLimit)
		if err != nil {
			return false, domain.ErrInvalidAmount{Reason: err.Error()}
		}
		min = limit.Decimal().Neg()
	case domain.AccountMerchant:
		if in.CreditLimit != "" {
			return false, domain.ErrInvalidAmount{Reason: "creditLimit applies to CARD accounts only"}
		}
	default:
		return false, domain.ErrInvalidAmount{Reason: "type must be CARD or MERCHANT"}
	}
	return s.repo.CreateAccount(ctx, in.AccountID, in.Type, min)
}

func (s *CardService) GetAccount(ctx context.Context, id uuid.UUID) (domain.Account, error) {
	return s.repo.GetAccount(ctx, id)
}
