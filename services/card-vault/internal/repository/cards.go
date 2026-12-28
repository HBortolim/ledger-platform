package repository

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

var (
	ErrNotFound        = errors.New("card not found")
	ErrOwnerConflict   = errors.New("owner already has a different card")
	ErrNumberCollision = errors.New("card number already exists")
)

const (
	uniqueViolation     = "23505"
	ownerConstraint     = "uq_cards_owner"
	numberIdxConstraint = "uq_cards_number_index"
)

type Card struct {
	ID, OwnerID uuid.UUID
	Ciphertext  []byte
	Index       []byte
	Last4       string
	ExpiryMonth int
	ExpiryYear  int
	KeyVersion  int
}

type CardRepository struct {
	pool *pgxpool.Pool
}

func NewCardRepository(pool *pgxpool.Pool) *CardRepository {
	return &CardRepository{pool: pool}
}

const insertCard = `
INSERT INTO vault_db.cards (card_id, owner_id, number_ciphertext, number_index, last4, expiry_month, expiry_year)
VALUES ($1, $2, $3, $4, $5, $6, $7)
ON CONFLICT (card_id) DO NOTHING`

const selectCard = `
SELECT card_id, owner_id, number_ciphertext, number_index, last4, expiry_month, expiry_year, key_version
FROM vault_db.cards WHERE card_id = $1`

const selectCardByIndex = `
SELECT card_id, owner_id, number_ciphertext, number_index, last4, expiry_month, expiry_year, key_version
FROM vault_db.cards WHERE number_index = $1`

// Insert is idempotent on the card id: when the id exists, created is false and existing holds the
// stored row so the caller can compare it with what it asked for.
func (r *CardRepository) Insert(ctx context.Context, c Card) (created bool, existing Card, err error) {
	tag, err := r.pool.Exec(ctx, insertCard,
		c.ID, c.OwnerID, c.Ciphertext, c.Index, c.Last4, c.ExpiryMonth, c.ExpiryYear)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == uniqueViolation {
			switch pgErr.ConstraintName {
			case ownerConstraint:
				return false, Card{}, ErrOwnerConflict
			case numberIdxConstraint:
				return false, Card{}, ErrNumberCollision
			}
		}
		return false, Card{}, fmt.Errorf("insert card: %w", err)
	}
	if tag.RowsAffected() == 1 {
		return true, c, nil
	}
	existing, err = r.Get(ctx, c.ID)
	return false, existing, err
}

func (r *CardRepository) Get(ctx context.Context, cardID uuid.UUID) (Card, error) {
	return r.scan(ctx, selectCard, cardID)
}

// FindByIndex looks a card up by the keyed hash of its number (used by tokenization).
func (r *CardRepository) FindByIndex(ctx context.Context, index []byte) (Card, error) {
	return r.scan(ctx, selectCardByIndex, index)
}

func (r *CardRepository) scan(ctx context.Context, query string, arg any) (Card, error) {
	var c Card
	err := r.pool.QueryRow(ctx, query, arg).Scan(
		&c.ID, &c.OwnerID, &c.Ciphertext, &c.Index, &c.Last4, &c.ExpiryMonth, &c.ExpiryYear, &c.KeyVersion)
	if errors.Is(err, pgx.ErrNoRows) {
		return Card{}, ErrNotFound
	}
	if err != nil {
		return Card{}, fmt.Errorf("read card: %w", err)
	}
	return c, nil
}
