package tests

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/HBortolim/ledger-platform/services/ledger-service/internal/domain"
	"github.com/HBortolim/ledger-platform/services/ledger-service/internal/handler"
	"github.com/HBortolim/ledger-platform/services/ledger-service/internal/repository"
	"github.com/HBortolim/ledger-platform/services/ledger-service/internal/service"
)

const holdTTL = 168 * time.Hour

func newHold(t *testing.T, card, merchant uuid.UUID, amount string) domain.Hold {
	t.Helper()
	m, err := domain.NewMoney(amount)
	if err != nil {
		t.Fatalf("NewMoney(%q) = %v", amount, err)
	}
	return domain.Hold{ID: uuid.New(), CardAccountID: card, MerchantAccountID: merchant, Amount: m}
}

// newCardAndMerchant registers a card with the given limit and a merchant, and returns their ids.
func newCardAndMerchant(t *testing.T, repo *repository.PostingRepository, limit string) (card, merchant uuid.UUID) {
	t.Helper()
	ctx := context.Background()
	card, merchant = uuid.New(), uuid.New()
	if _, err := repo.CreateAccount(ctx, card, domain.AccountCard, dec(limit).Neg()); err != nil {
		t.Fatalf("CreateAccount(card) = %v", err)
	}
	if _, err := repo.CreateAccount(ctx, merchant, domain.AccountMerchant, dec("0")); err != nil {
		t.Fatalf("CreateAccount(merchant) = %v", err)
	}
	return card, merchant
}

func requireAccount(t *testing.T, repo *repository.PostingRepository, id uuid.UUID, balance, held, available string) {
	t.Helper()
	acc, err := repo.GetAccount(context.Background(), id)
	if err != nil {
		t.Fatalf("GetAccount() = %v", err)
	}
	avail, _ := acc.Available()
	if !acc.Balance.Equal(dec(balance)) || !acc.Held.Equal(dec(held)) || !avail.Equal(dec(available)) {
		t.Errorf("account = balance %s held %s available %s, want %s %s %s",
			acc.Balance, acc.Held, avail, balance, held, available)
	}
}

func TestHolds(t *testing.T) {
	_, appDSN := setupLedgerDB(t)
	ctx := context.Background()

	pool, err := pgxpool.New(ctx, appDSN)
	if err != nil {
		t.Fatalf("pgxpool.New() = %v", err)
	}
	t.Cleanup(pool.Close)
	repo := repository.NewPostingRepository(pool, testDailyCap, systemFundingAccountID)

	count := func(query string, args ...any) int {
		var n int
		if err := pool.QueryRow(ctx, query, args...).Scan(&n); err != nil {
			t.Fatalf("%s: %v", query, err)
		}
		return n
	}

	t.Run("TestAuthorizeReducesAvailable", func(t *testing.T) {
		card, merchant := newCardAndMerchant(t, repo, "100.00")
		entriesBefore := count("SELECT count(*) FROM ledger_db.ledger_entries")
		outboxBefore := count("SELECT count(*) FROM ledger_db.outbox")

		h, created, err := repo.Authorize(ctx, newHold(t, card, merchant, "60.00"), holdTTL)
		if err != nil || !created {
			t.Fatalf("Authorize() = (%v, %v), want (created, nil)", created, err)
		}
		if h.Status != domain.HoldActive || !h.ExpiresAt.After(time.Now().Add(holdTTL-time.Minute)) {
			t.Errorf("hold = %+v, want ACTIVE expiring in about %s", h, holdTTL)
		}
		requireAccount(t, repo, card, "0", "60.00", "40.00")
		if n := count("SELECT count(*) FROM ledger_db.ledger_entries"); n != entriesBefore {
			t.Errorf("ledger_entries grew by %d, want 0", n-entriesBefore)
		}
		if n := count("SELECT count(*) FROM ledger_db.outbox"); n != outboxBefore {
			t.Errorf("outbox grew by %d, want 0", n-outboxBefore)
		}
	})

	t.Run("TestAuthorizeBeyondLimit", func(t *testing.T) {
		card, merchant := newCardAndMerchant(t, repo, "100.00")
		_, _, err := repo.Authorize(ctx, newHold(t, card, merchant, "100.01"), holdTTL)
		var insufficient domain.ErrInsufficientCredit
		if !errors.As(err, &insufficient) || insufficient.AccountID != card {
			t.Fatalf("Authorize(100.01) = %v, want ErrInsufficientCredit for %s", err, card)
		}
		if _, _, err := repo.Authorize(ctx, newHold(t, card, merchant, "100.00"), holdTTL); err != nil {
			t.Errorf("Authorize(100.00) = %v, want nil (exactly the limit)", err)
		}
	})

	t.Run("TestAuthorizeReplayAndConflict", func(t *testing.T) {
		card, merchant := newCardAndMerchant(t, repo, "100.00")
		h := newHold(t, card, merchant, "30.00")
		if _, created, err := repo.Authorize(ctx, h, holdTTL); err != nil || !created {
			t.Fatalf("first Authorize() = (%v, %v)", created, err)
		}
		if _, created, err := repo.Authorize(ctx, h, holdTTL); err != nil || created {
			t.Fatalf("replay Authorize() = (created %v, err %v), want (false, nil)", created, err)
		}
		requireAccount(t, repo, card, "0", "30.00", "70.00") // counted once

		other := h
		other.Amount = newHold(t, card, merchant, "31.00").Amount
		if _, _, err := repo.Authorize(ctx, other, holdTTL); !errors.Is(err, domain.ErrHoldConflict) {
			t.Errorf("same id, other amount = %v, want ErrHoldConflict", err)
		}
		otherCard, _ := newCardAndMerchant(t, repo, "100.00")
		other = h
		other.CardAccountID = otherCard
		if _, _, err := repo.Authorize(ctx, other, holdTTL); !errors.Is(err, domain.ErrHoldConflict) {
			t.Errorf("same id, other card = %v, want ErrHoldConflict", err)
		}
		requireAccount(t, repo, card, "0", "30.00", "70.00")
	})

	t.Run("TestExpiredHoldFreesCredit", func(t *testing.T) { // TST-CARD-4
		card, merchant := newCardAndMerchant(t, repo, "100.00")
		h, _, err := repo.Authorize(ctx, newHold(t, card, merchant, "100.00"), 50*time.Millisecond)
		if err != nil {
			t.Fatalf("Authorize() = %v", err)
		}
		time.Sleep(150 * time.Millisecond)
		if _, _, err := repo.Authorize(ctx, newHold(t, card, merchant, "100.00"), holdTTL); err != nil {
			t.Fatalf("Authorize after expiry = %v, want nil", err)
		}
		got, err := repo.GetHold(ctx, h.ID)
		if err != nil || got.Status != domain.HoldExpired {
			t.Errorf("GetHold() = (%s, %v), want EXPIRED", got.Status, err)
		}
	})

	t.Run("TestVoid", func(t *testing.T) {
		card, merchant := newCardAndMerchant(t, repo, "100.00")
		h, _, err := repo.Authorize(ctx, newHold(t, card, merchant, "100.00"), holdTTL)
		if err != nil {
			t.Fatalf("Authorize() = %v", err)
		}
		got, err := repo.Void(ctx, h.ID)
		if err != nil || got.Status != domain.HoldVoided {
			t.Fatalf("Void() = (%s, %v), want VOIDED", got.Status, err)
		}
		requireAccount(t, repo, card, "0", "0", "100.00")
		if got, err := repo.Void(ctx, h.ID); err != nil || got.Status != domain.HoldVoided {
			t.Errorf("second Void() = (%s, %v), want VOIDED, nil", got.Status, err)
		}

		short, _, err := repo.Authorize(ctx, newHold(t, card, merchant, "10.00"), 30*time.Millisecond)
		if err != nil {
			t.Fatalf("Authorize(short) = %v", err)
		}
		time.Sleep(100 * time.Millisecond)
		if _, err := repo.Void(ctx, short.ID); err != nil {
			t.Errorf("Void(expired) = %v, want nil", err)
		}

		if _, err := repo.Void(ctx, uuid.New()); !errors.Is(err, domain.ErrHoldNotFound) {
			t.Errorf("Void(unknown) = %v, want ErrHoldNotFound", err)
		}
		if _, err := repo.GetHold(ctx, uuid.New()); !errors.Is(err, domain.ErrHoldNotFound) {
			t.Errorf("GetHold(unknown) = %v, want ErrHoldNotFound", err)
		}
	})

	t.Run("TestAuthorizeDailyCap", func(t *testing.T) {
		capped := repository.NewPostingRepository(pool, dec("50.00"), systemFundingAccountID)
		card, merchant := newCardAndMerchant(t, capped, "1000.00")
		if _, _, err := capped.Authorize(ctx, newHold(t, card, merchant, "30.00"), holdTTL); err != nil {
			t.Fatalf("first Authorize() = %v", err)
		}
		_, _, err := capped.Authorize(ctx, newHold(t, card, merchant, "30.00"), holdTTL)
		var capErr domain.ErrDailyCapExceeded
		if !errors.As(err, &capErr) {
			t.Fatalf("second Authorize() = %v, want ErrDailyCapExceeded", err)
		}
	})

	t.Run("HTTP/AuthorizeGetVoid", func(t *testing.T) {
		gin.SetMode(gin.TestMode)
		router := gin.New()
		handler.RegisterRoutes(router, pool,
			handler.NewPostingHandler(service.NewPostingService(repo)),
			handler.NewReconciliationHandler(nil),
			handler.NewCardHandler(service.NewCardService(repo)))
		do := func(method, path string, body any) (int, map[string]string) {
			raw, _ := json.Marshal(body)
			req := httptest.NewRequest(method, path, bytes.NewReader(raw))
			req.Header.Set("Content-Type", "application/json")
			w := httptest.NewRecorder()
			router.ServeHTTP(w, req)
			var got map[string]string
			_ = json.Unmarshal(w.Body.Bytes(), &got)
			return w.Code, got
		}
		card, merchant := newCardAndMerchant(t, repo, "100.00")
		hold := uuid.New()
		body := map[string]any{"holdId": hold, "cardAccountId": card, "merchantAccountId": merchant, "amount": "60.00"}

		if code, got := do(http.MethodPost, "/ledger/holds", body); code != http.StatusCreated || got["status"] != "ACTIVE" || got["capturedAmount"] != "0.00" {
			t.Fatalf("authorize = %d %v, want 201 ACTIVE", code, got)
		}
		if code, _ := do(http.MethodPost, "/ledger/holds", body); code != http.StatusOK {
			t.Errorf("replay = %d, want 200", code)
		}
		body["amount"] = "61.00"
		if code, got := do(http.MethodPost, "/ledger/holds", body); code != http.StatusConflict || got["code"] != "HOLD_CONFLICT" {
			t.Errorf("conflict = %d %v, want 409 HOLD_CONFLICT", code, got)
		}
		body["holdId"], body["amount"] = uuid.New(), "40.01"
		if code, got := do(http.MethodPost, "/ledger/holds", body); code != http.StatusUnprocessableEntity || got["code"] != "INSUFFICIENT_CREDIT" {
			t.Errorf("over limit = %d %v, want 422 INSUFFICIENT_CREDIT", code, got)
		}
		if code, got := do(http.MethodGet, "/ledger/holds/"+hold.String(), nil); code != http.StatusOK || got["status"] != "ACTIVE" {
			t.Errorf("get = %d %v, want 200 ACTIVE", code, got)
		}
		for range 2 {
			if code, got := do(http.MethodPost, "/ledger/holds/"+hold.String()+"/void", nil); code != http.StatusOK || got["status"] != "VOIDED" {
				t.Errorf("void = %d %v, want 200 VOIDED", code, got)
			}
		}
		if code, got := do(http.MethodGet, "/ledger/holds/"+uuid.NewString(), nil); code != http.StatusNotFound || got["code"] != "HOLD_NOT_FOUND" {
			t.Errorf("unknown = %d %v, want 404 HOLD_NOT_FOUND", code, got)
		}
	})

	t.Run("TestAuthorizeUnknownAccounts", func(t *testing.T) {
		card, merchant := newCardAndMerchant(t, repo, "100.00")
		wallet := uuid.New()
		seedAccountBalance(t, pool, wallet, "500.00")
		for name, h := range map[string]domain.Hold{
			"unknown card":     newHold(t, uuid.New(), merchant, "1.00"),
			"unknown merchant": newHold(t, card, uuid.New(), "1.00"),
			"wallet as card":   newHold(t, wallet, merchant, "1.00"),
			"card as merchant": newHold(t, card, card, "1.00"),
		} {
			if _, _, err := repo.Authorize(ctx, h, holdTTL); !errors.Is(err, domain.ErrAccountNotFound) {
				t.Errorf("%s: Authorize() = %v, want ErrAccountNotFound", name, err)
			}
			if n := count("SELECT count(*) FROM ledger_db.holds WHERE id = $1", h.ID); n != 0 {
				t.Errorf("%s: %d hold rows written, want 0", name, n)
			}
		}
	})
}

func TestConcurrentAuthorizationsNeverExceedLimit(t *testing.T) { // TST-CARD-1
	_, appDSN := setupLedgerDBHighConcurrency(t)
	ctx := context.Background()
	pool := newHighConcurrencyPool(t, appDSN)
	repo := repository.NewPostingRepository(pool, testDailyCap, systemFundingAccountID)
	card, merchant := newCardAndMerchant(t, repo, "100.00")

	var ok, noCredit, other atomic.Int32
	var wg sync.WaitGroup
	for range 50 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _, err := repo.Authorize(ctx, newHold(t, card, merchant, "10.00"), holdTTL)
			var insufficient domain.ErrInsufficientCredit
			switch {
			case err == nil:
				ok.Add(1)
			case errors.As(err, &insufficient):
				noCredit.Add(1)
			default:
				other.Add(1)
				t.Errorf("Authorize() = %v", err)
			}
		}()
	}
	wg.Wait()

	if ok.Load() != 10 || noCredit.Load() != 40 || other.Load() != 0 {
		t.Fatalf("succeeded %d, no credit %d, other %d; want 10, 40, 0", ok.Load(), noCredit.Load(), other.Load())
	}
	requireAccount(t, repo, card, "0", "100.00", "0")
}
