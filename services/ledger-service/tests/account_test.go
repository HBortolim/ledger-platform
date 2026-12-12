package tests

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/HBortolim/ledger-platform/services/ledger-service/internal/domain"
	"github.com/HBortolim/ledger-platform/services/ledger-service/internal/handler"
	"github.com/HBortolim/ledger-platform/services/ledger-service/internal/repository"
	"github.com/HBortolim/ledger-platform/services/ledger-service/internal/service"
)

// One container for the whole file; every subtest uses fresh account ids.
func TestTypedAccounts(t *testing.T) {
	ownerDSN, appDSN := setupLedgerDB(t)
	_ = ownerDSN
	ctx := context.Background()

	pool, err := pgxpool.New(ctx, appDSN)
	if err != nil {
		t.Fatalf("pgxpool.New() = error %v, want nil", err)
	}
	t.Cleanup(pool.Close)

	repo := repository.NewPostingRepository(pool, testDailyCap, systemFundingAccountID)
	if err := repo.EnsureSystemAccount(ctx); err != nil {
		t.Fatalf("EnsureSystemAccount() = error %v, want nil", err)
	}

	gin.SetMode(gin.TestMode)
	router := gin.New()
	handler.RegisterRoutes(router, pool,
		handler.NewPostingHandler(service.NewPostingService(repo)),
		handler.NewReconciliationHandler(nil),
		handler.NewCardHandler(service.NewCardService(repo)))

	t.Run("TestCreateAccountIsIdempotent", func(t *testing.T) {
		id := uuid.New()
		created, err := repo.CreateAccount(ctx, id, domain.AccountCard, dec("-5000.00"))
		if err != nil || !created {
			t.Fatalf("first CreateAccount() = (%v, %v), want (true, nil)", created, err)
		}
		created, err = repo.CreateAccount(ctx, id, domain.AccountCard, dec("-5000.00"))
		if err != nil || created {
			t.Fatalf("second CreateAccount() = (%v, %v), want (false, nil)", created, err)
		}
		_, err = repo.CreateAccount(ctx, id, domain.AccountCard, dec("-100.00"))
		if !errors.Is(err, domain.ErrAccountConflict) {
			t.Fatalf("CreateAccount() with another limit = %v, want ErrAccountConflict", err)
		}
	})

	t.Run("TestGetCardAccount", func(t *testing.T) {
		id := uuid.New()
		if _, err := repo.CreateAccount(ctx, id, domain.AccountCard, dec("-5000.00")); err != nil {
			t.Fatalf("CreateAccount() = error %v", err)
		}
		acc, err := repo.GetAccount(ctx, id)
		if err != nil {
			t.Fatalf("GetAccount() = error %v", err)
		}
		if acc.Type != domain.AccountCard || !acc.Balance.IsZero() || acc.MinBalance == nil ||
			!acc.MinBalance.Equal(dec("-5000.00")) {
			t.Errorf("account = %+v, want CARD balance 0 minimum -5000.00", acc)
		}
		if avail, ok := acc.Available(); !ok || !avail.Equal(dec("5000.00")) {
			t.Errorf("Available() = (%s, %v), want (5000.00, true)", avail, ok)
		}

		if _, err := repo.GetAccount(ctx, uuid.New()); !errors.Is(err, domain.ErrAccountNotFound) {
			t.Errorf("GetAccount(unknown) = %v, want ErrAccountNotFound", err)
		}
	})

	t.Run("TestCreateAccountOnExistingWalletRowConflicts", func(t *testing.T) {
		wallet := uuid.New()
		seedAccountBalance(t, pool, wallet, "10.00")
		if err := repo.Post(ctx, newBalancedTransfer(wallet, uuid.New(), "1.00")); err != nil {
			t.Fatalf("Post() = error %v", err)
		}
		_, err := repo.CreateAccount(ctx, wallet, domain.AccountCard, dec("-5000.00"))
		if !errors.Is(err, domain.ErrAccountConflict) {
			t.Fatalf("CreateAccount(on wallet) = %v, want ErrAccountConflict", err)
		}
	})

	t.Run("TestPostingRejectsCardAccount", func(t *testing.T) {
		card, wallet := uuid.New(), uuid.New()
		if _, err := repo.CreateAccount(ctx, card, domain.AccountCard, dec("-5000.00")); err != nil {
			t.Fatalf("CreateAccount() = error %v", err)
		}
		seedAccountBalance(t, pool, wallet, "50.00")

		for name, tx := range map[string]domain.LedgerTransaction{
			"debit card":  newBalancedTransfer(card, wallet, "10.00"),
			"credit card": newBalancedTransfer(wallet, card, "10.00"),
		} {
			err := repo.Post(ctx, tx)
			var notPostable domain.ErrCardAccountNotPostable
			if !errors.As(err, &notPostable) || notPostable.AccountID != card {
				t.Errorf("%s: Post() = %v, want ErrCardAccountNotPostable for %s", name, err, card)
			}
			var n int
			if err := pool.QueryRow(ctx, "SELECT count(*) FROM ledger_db.ledger_transactions WHERE id = $1", tx.ID).Scan(&n); err != nil || n != 0 {
				t.Errorf("%s: ledger_transactions rows = %d (err %v), want 0", name, n, err)
			}
		}

		// The same rule over HTTP.
		txID := uuid.New()
		body, _ := json.Marshal(map[string]any{
			"transactionId": txID, "type": "TRANSFER",
			"entries": []map[string]string{
				{"accountId": wallet.String(), "entryType": "DEBIT", "amount": "10.00"},
				{"accountId": card.String(), "entryType": "CREDIT", "amount": "10.00"},
			},
		})
		req := httptest.NewRequest(http.MethodPost, "/ledger/postings", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		var errBody struct{ Code string }
		_ = json.Unmarshal(w.Body.Bytes(), &errBody)
		if w.Code != http.StatusUnprocessableEntity || errBody.Code != "CARD_ACCOUNT_NOT_POSTABLE" {
			t.Errorf("HTTP = %d %s, want 422 CARD_ACCOUNT_NOT_POSTABLE", w.Code, w.Body.String())
		}
	})

	t.Run("TestSystemAccountStillOverdraws", func(t *testing.T) {
		wallet := uuid.New()
		if err := repo.Post(ctx, newBalancedTransfer(systemFundingAccountID, wallet, "250.00")); err != nil {
			t.Fatalf("Post() from system account = error %v, want nil", err)
		}
	})

	t.Run("TestWalletStillCannotOverdraw", func(t *testing.T) {
		wallet := uuid.New()
		seedAccountBalance(t, pool, wallet, "5.00")
		err := repo.Post(ctx, newBalancedTransfer(wallet, uuid.New(), "5.01"))
		var insufficient domain.ErrInsufficientFunds
		if !errors.As(err, &insufficient) {
			t.Fatalf("Post() = %v, want ErrInsufficientFunds", err)
		}
	})

	t.Run("HTTP/CreateAndGetAccount", func(t *testing.T) {
		id := uuid.New()
		do := func(method, path string, body any) *httptest.ResponseRecorder {
			var r *bytes.Reader
			if body != nil {
				raw, _ := json.Marshal(body)
				r = bytes.NewReader(raw)
			} else {
				r = bytes.NewReader(nil)
			}
			req := httptest.NewRequest(method, path, r)
			req.Header.Set("Content-Type", "application/json")
			w := httptest.NewRecorder()
			router.ServeHTTP(w, req)
			return w
		}
		create := map[string]any{"accountId": id, "type": "CARD", "creditLimit": "5000.00"}

		if w := do(http.MethodPost, "/ledger/accounts", create); w.Code != http.StatusCreated {
			t.Fatalf("first create = %d %s, want 201", w.Code, w.Body.String())
		}
		if w := do(http.MethodPost, "/ledger/accounts", create); w.Code != http.StatusOK {
			t.Fatalf("identical create = %d %s, want 200", w.Code, w.Body.String())
		}
		create["creditLimit"] = "100.00"
		if w := do(http.MethodPost, "/ledger/accounts", create); w.Code != http.StatusConflict {
			t.Fatalf("different limit = %d %s, want 409", w.Code, w.Body.String())
		}
		create["creditLimit"] = "0.00"
		if w := do(http.MethodPost, "/ledger/accounts", create); w.Code != http.StatusUnprocessableEntity {
			t.Fatalf("zero limit = %d %s, want 422", w.Code, w.Body.String())
		}

		w := do(http.MethodGet, "/ledger/accounts/"+id.String(), nil)
		if w.Code != http.StatusOK {
			t.Fatalf("get = %d %s, want 200", w.Code, w.Body.String())
		}
		var got map[string]string
		_ = json.Unmarshal(w.Body.Bytes(), &got)
		want := map[string]string{
			"accountId": id.String(), "type": "CARD", "balance": "0.00",
			"minimumBalance": "-5000.00", "held": "0.00", "available": "5000.00",
		}
		for k, v := range want {
			if got[k] != v {
				t.Errorf("%s = %q, want %q (body %s)", k, got[k], v, w.Body.String())
			}
		}

		if w := do(http.MethodGet, "/ledger/accounts/"+uuid.NewString(), nil); w.Code != http.StatusNotFound {
			t.Errorf("unknown account = %d, want 404", w.Code)
		}

		merchant := map[string]any{"accountId": uuid.New(), "type": "MERCHANT"}
		if w := do(http.MethodPost, "/ledger/accounts", merchant); w.Code != http.StatusCreated {
			t.Errorf("merchant create = %d %s, want 201", w.Code, w.Body.String())
		}
	})
}
