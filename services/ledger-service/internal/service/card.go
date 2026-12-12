package service

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"github.com/HBortolim/ledger-platform/services/ledger-service/internal/domain"
	"github.com/HBortolim/ledger-platform/services/ledger-service/internal/metrics"
)

const DefaultHoldTTL = 168 * time.Hour

type CardRepository interface {
	CreateAccount(ctx context.Context, id uuid.UUID, t domain.AccountType, min decimal.Decimal) (bool, error)
	GetAccount(ctx context.Context, id uuid.UUID) (domain.Account, error)
	Authorize(ctx context.Context, h domain.Hold, ttl time.Duration) (domain.Hold, bool, error)
	Void(ctx context.Context, holdID uuid.UUID) (domain.Hold, error)
	GetHold(ctx context.Context, holdID uuid.UUID) (domain.Hold, error)
}

// CardService is the home of the card routes: accounts now, holds, captures and refunds later.
type CardService struct {
	repo    CardRepository
	holdTTL time.Duration
}

type CardOption func(*CardService)

// WithHoldTTL sets how long a new hold lasts; the default is DefaultHoldTTL.
func WithHoldTTL(d time.Duration) CardOption {
	return func(s *CardService) { s.holdTTL = d }
}

func NewCardService(repo CardRepository, opts ...CardOption) *CardService {
	s := &CardService{repo: repo, holdTTL: DefaultHoldTTL}
	for _, o := range opts {
		o(s)
	}
	return s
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

type AuthorizeInput struct {
	HoldID            uuid.UUID
	CardAccountID     uuid.UUID
	MerchantAccountID uuid.UUID
	Amount            string
}

// Authorize returns created=false when the same hold already exists.
func (s *CardService) Authorize(ctx context.Context, in AuthorizeInput) (hold domain.Hold, created bool, err error) {
	amount, err := domain.NewMoney(in.Amount)
	if err != nil {
		return domain.Hold{}, false, domain.ErrInvalidAmount{Reason: err.Error()}
	}
	hold, created, err = s.repo.Authorize(ctx, domain.Hold{
		ID:                in.HoldID,
		CardAccountID:     in.CardAccountID,
		MerchantAccountID: in.MerchantAccountID,
		Amount:            amount,
	}, s.holdTTL)
	metrics.HoldsTotal.WithLabelValues("authorize", holdOutcome(created, err)).Inc()
	return hold, created, err
}

func (s *CardService) Void(ctx context.Context, holdID uuid.UUID) (domain.Hold, error) {
	hold, err := s.repo.Void(ctx, holdID)
	status := holdOutcome(true, err)
	if status == "created" {
		status = "ok" // a void creates nothing
	}
	metrics.HoldsTotal.WithLabelValues("void", status).Inc()
	return hold, err
}

func (s *CardService) GetHold(ctx context.Context, holdID uuid.UUID) (domain.Hold, error) {
	return s.repo.GetHold(ctx, holdID)
}

// holdOutcome is a metric label: created, replay, rejected (the caller's fault) or error.
// Void maps created to ok.
func holdOutcome(created bool, err error) string {
	var (
		credit    domain.ErrInsufficientCredit
		dailyCap  domain.ErrDailyCapExceeded
		invalidOK = errors.Is(err, domain.ErrHoldConflict) || errors.Is(err, domain.ErrHoldNotFound) ||
			errors.Is(err, domain.ErrHoldNotActive) || errors.Is(err, domain.ErrAccountNotFound)
	)
	switch {
	case err == nil && created:
		return "created"
	case err == nil:
		return "replay"
	case invalidOK, errors.As(err, &credit), errors.As(err, &dailyCap):
		return "rejected"
	default:
		return "error"
	}
}
