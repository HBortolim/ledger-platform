package service

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"time"

	"github.com/google/uuid"

	"github.com/HBortolim/ledger-platform/services/card-vault/internal/cardnum"
	"github.com/HBortolim/ledger-platform/services/card-vault/internal/repository"
	"github.com/HBortolim/ledger-platform/services/card-vault/internal/vaultcrypto"
)

var (
	ErrNotFound      = repository.ErrNotFound
	ErrOwnerConflict = repository.ErrOwnerConflict
)

// A new random number can, very rarely, collide with an existing one.
const maxGenerateAttempts = 5

// A card is valid for this many years from the month it is issued.
const cardLifetimeYears = 3

type IssuedCard struct {
	CardID      uuid.UUID
	Last4       string
	ExpiryMonth int
	ExpiryYear  int
}

type Revealed struct {
	Number      string
	ExpiryMonth int
	ExpiryYear  int
	CVV         string
}

type CardService struct {
	repo *repository.CardRepository
	keys vaultcrypto.Keys
	log  *slog.Logger
	now  func() time.Time
	rand io.Reader
}

type Option func(*CardService)

// WithClock fixes the time, for tests of the expiry date.
func WithClock(now func() time.Time) Option { return func(s *CardService) { s.now = now } }

func NewCardService(repo *repository.CardRepository, keys vaultcrypto.Keys, log *slog.Logger, opts ...Option) *CardService {
	s := &CardService{repo: repo, keys: keys, log: log, now: time.Now, rand: rand.Reader}
	for _, opt := range opts {
		opt(s)
	}
	return s
}

// Issue creates the card, or returns the one already issued for the same ids. It never logs the
// number: only the card id and the last four digits.
func (s *CardService) Issue(ctx context.Context, cardID, ownerID uuid.UUID) (IssuedCard, bool, error) {
	if existing, err := s.repo.Get(ctx, cardID); err == nil {
		return s.replay(existing, ownerID)
	} else if !errors.Is(err, repository.ErrNotFound) {
		return IssuedCard{}, false, err
	}

	now := s.now().UTC()
	month, year := int(now.Month()), now.Year()+cardLifetimeYears

	for attempt := 0; attempt < maxGenerateAttempts; attempt++ {
		number, err := cardnum.Generate(s.rand)
		if err != nil {
			return IssuedCard{}, false, fmt.Errorf("generate card number: %w", err)
		}
		ciphertext, err := s.keys.Encrypt(number, cardID)
		if err != nil {
			return IssuedCard{}, false, err
		}
		created, stored, err := s.repo.Insert(ctx, repository.Card{
			ID: cardID, OwnerID: ownerID, Ciphertext: ciphertext, Index: s.keys.Index(number),
			Last4: number[len(number)-4:], ExpiryMonth: month, ExpiryYear: year,
		})
		if errors.Is(err, repository.ErrNumberCollision) {
			continue
		}
		if err != nil {
			return IssuedCard{}, false, err
		}
		if !created {
			return s.replay(stored, ownerID) // another request issued it first
		}
		s.log.InfoContext(ctx, "card issued", slog.String("card_id", cardID.String()), slog.String("last4", stored.Last4))
		return toIssued(stored), true, nil
	}
	return IssuedCard{}, false, fmt.Errorf("no free card number after %d attempts", maxGenerateAttempts)
}

func (s *CardService) replay(existing repository.Card, ownerID uuid.UUID) (IssuedCard, bool, error) {
	if existing.OwnerID != ownerID {
		return IssuedCard{}, false, ErrOwnerConflict
	}
	return toIssued(existing), false, nil
}

func toIssued(c repository.Card) IssuedCard {
	return IssuedCard{CardID: c.ID, Last4: c.Last4, ExpiryMonth: c.ExpiryMonth, ExpiryYear: c.ExpiryYear}
}

// Reveal returns the full details to the card's owner. Anyone else gets ErrNotFound, the same as
// for a card that does not exist, so the route does not tell a stranger which ids are cards.
func (s *CardService) Reveal(ctx context.Context, cardID, callerID uuid.UUID) (Revealed, error) {
	card, err := s.repo.Get(ctx, cardID)
	if err != nil {
		return Revealed{}, err
	}
	if !sameUser(card.OwnerID, callerID) {
		return Revealed{}, ErrNotFound
	}
	number, err := s.keys.Decrypt(card.Ciphertext, card.ID)
	if err != nil {
		return Revealed{}, err
	}
	s.log.InfoContext(ctx, "card revealed", slog.String("card_id", cardID.String()))
	return Revealed{
		Number:      number,
		ExpiryMonth: card.ExpiryMonth,
		ExpiryYear:  card.ExpiryYear,
		CVV:         s.keys.CVV(number, card.ExpiryMonth, card.ExpiryYear),
	}, nil
}

func sameUser(a, b uuid.UUID) bool {
	return subtle.ConstantTimeCompare(a[:], b[:]) == 1
}
