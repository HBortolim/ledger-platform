package repository

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"github.com/HBortolim/ledger-platform/services/ledger-service/internal/domain"
)

// lockedAccount is an account row read FOR UPDATE: nothing else can change it until commit.
type lockedAccount struct {
	balance     decimal.Decimal
	entrySeq    int64
	accountType domain.AccountType
	minBalance  *decimal.Decimal
}

func (l lockedAccount) account(id uuid.UUID) domain.Account {
	return domain.Account{ID: id, Type: l.accountType, Balance: l.balance, MinBalance: l.minBalance}
}

// lockAccounts locks rows in the order given; callers pass sorted ids so overlapping
// transactions cannot deadlock.
func lockAccounts(ctx context.Context, tx pgx.Tx, ids []uuid.UUID) (map[uuid.UUID]lockedAccount, error) {
	out := make(map[uuid.UUID]lockedAccount, len(ids))
	for _, id := range ids {
		var (
			balStr  string
			minStr  *string
			accType string
			seq     int64
		)
		err := tx.QueryRow(ctx,
			`SELECT balance::text, min_balance::text, account_type, entry_seq
			   FROM ledger_db.account_balances_locked
			  WHERE account_id = $1
			    FOR UPDATE`,
			id,
		).Scan(&balStr, &minStr, &accType, &seq)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, domain.ErrAccountNotFound
		}
		if err != nil {
			return nil, fmt.Errorf("lock account %s: %w", id, err)
		}
		bal, err := decimal.NewFromString(balStr)
		if err != nil {
			return nil, fmt.Errorf("parse locked balance for %s: %w", id, err)
		}
		la := lockedAccount{balance: bal, entrySeq: seq, accountType: domain.AccountType(accType)}
		if minStr != nil {
			m, err := decimal.NewFromString(*minStr)
			if err != nil {
				return nil, fmt.Errorf("parse minimum balance for %s: %w", id, err)
			}
			la.minBalance = &m
		}
		out[id] = la
	}
	return out, nil
}

// CreateAccount registers a typed account. It is idempotent: the same id, type and minimum
// again returns created=false; any difference is ErrAccountConflict. An id that postings have
// already touched is a WALLET row, so it conflicts.
func (r *PostingRepository) CreateAccount(ctx context.Context, id uuid.UUID, t domain.AccountType, min decimal.Decimal) (bool, error) {
	tag, err := r.pool.Exec(ctx,
		`INSERT INTO ledger_db.account_balances_locked(account_id, balance, account_type, min_balance)
		 VALUES ($1, 0, $2, $3::numeric)
		 ON CONFLICT (account_id) DO NOTHING`,
		id, string(t), min.StringFixed(2),
	)
	if err != nil {
		return false, fmt.Errorf("insert account: %w", err)
	}
	if tag.RowsAffected() == 1 {
		return true, nil
	}
	existing, err := r.GetAccount(ctx, id)
	if err != nil {
		return false, err
	}
	if existing.Type != t || existing.MinBalance == nil || !existing.MinBalance.Equal(min) {
		return false, domain.ErrAccountConflict
	}
	return false, nil
}

// GetAccount reads without locking, so the figures are a snapshot.
func (r *PostingRepository) GetAccount(ctx context.Context, id uuid.UUID) (domain.Account, error) {
	var (
		balStr  string
		minStr  *string
		accType string
	)
	err := r.pool.QueryRow(ctx,
		`SELECT balance::text, min_balance::text, account_type
		   FROM ledger_db.account_balances_locked
		  WHERE account_id = $1`,
		id,
	).Scan(&balStr, &minStr, &accType)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Account{}, domain.ErrAccountNotFound
	}
	if err != nil {
		return domain.Account{}, fmt.Errorf("query account: %w", err)
	}
	bal, err := decimal.NewFromString(balStr)
	if err != nil {
		return domain.Account{}, fmt.Errorf("parse balance for %s: %w", id, err)
	}
	acc := domain.Account{ID: id, Type: domain.AccountType(accType), Balance: bal}
	if acc.Type == domain.AccountCard {
		if acc.Held, err = activeHeld(ctx, r.pool, id); err != nil {
			return domain.Account{}, err
		}
	}
	if minStr != nil {
		m, err := decimal.NewFromString(*minStr)
		if err != nil {
			return domain.Account{}, fmt.Errorf("parse minimum balance for %s: %w", id, err)
		}
		acc.MinBalance = &m
	}
	return acc, nil
}

// EnsureSystemAccount makes the configured system funding account a floorless SYSTEM account.
// Migration 0007 does this for the default id; this covers a SYSTEM_ACCOUNT_ID override.
func (r *PostingRepository) EnsureSystemAccount(ctx context.Context) error {
	_, err := r.pool.Exec(ctx,
		`INSERT INTO ledger_db.account_balances_locked(account_id, balance, account_type, min_balance)
		 VALUES ($1, 0, 'SYSTEM', NULL)
		 ON CONFLICT (account_id) DO UPDATE SET account_type = 'SYSTEM', min_balance = NULL`,
		r.systemAccountID,
	)
	if err != nil {
		return fmt.Errorf("ensure system account: %w", err)
	}
	return nil
}
