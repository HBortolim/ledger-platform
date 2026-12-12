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

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/HBortolim/ledger-platform/services/ledger-service/internal/domain"
	"github.com/HBortolim/ledger-platform/services/ledger-service/internal/handler"
	"github.com/HBortolim/ledger-platform/services/ledger-service/internal/repository"
	"github.com/HBortolim/ledger-platform/services/ledger-service/internal/service"
)

// capturedCard returns a card (limit 100.00) and merchant with one capture of 45.00.
func capturedCard(t *testing.T, repo *repository.PostingRepository) (card, merchant, captureTx uuid.UUID) {
	t.Helper()
	ctx := context.Background()
	card, merchant = newCardAndMerchant(t, repo, "100.00")
	h, _, err := repo.Authorize(ctx, newHold(t, card, merchant, "60.00"), holdTTL)
	if err != nil {
		t.Fatalf("Authorize() = %v", err)
	}
	captureTx = uuid.New()
	if _, err := repo.Capture(ctx, h.ID, captureTx, money(t, "45.00")); err != nil {
		t.Fatalf("Capture() = %v", err)
	}
	return card, merchant, captureTx
}

func TestRefund(t *testing.T) {
	_, appDSN := setupLedgerDB(t)
	ctx := context.Background()

	pool, err := pgxpool.New(ctx, appDSN)
	if err != nil {
		t.Fatalf("pgxpool.New() = %v", err)
	}
	t.Cleanup(pool.Close)
	repo := repository.NewPostingRepository(pool, testDailyCap, systemFundingAccountID)

	t.Run("TestRefundPartialThenRest", func(t *testing.T) {
		card, merchant, capture := capturedCard(t, repo)
		first, second := uuid.New(), uuid.New()

		if created, err := repo.Refund(ctx, first, capture, money(t, "20.00")); err != nil || !created {
			t.Fatalf("first Refund() = (%v, %v), want (true, nil)", created, err)
		}
		requireAccount(t, repo, card, "-25.00", "0", "75.00")
		requireAccount(t, repo, merchant, "25.00", "0", "25.00")

		if created, err := repo.Refund(ctx, second, capture, money(t, "25.00")); err != nil || !created {
			t.Fatalf("second Refund() = (%v, %v), want (true, nil)", created, err)
		}
		requireAccount(t, repo, card, "0", "0", "100.00")
		requireAccount(t, repo, merchant, "0", "0", "0")

		for _, id := range []uuid.UUID{first, second} {
			var typ string
			var reverses uuid.UUID
			if err := pool.QueryRow(ctx,
				"SELECT type, reverses_transaction_id FROM ledger_db.ledger_transactions WHERE id = $1", id).Scan(&typ, &reverses); err != nil {
				t.Fatalf("read refund %s: %v", id, err)
			}
			if typ != "CARD_REFUND" || reverses != capture {
				t.Errorf("refund %s = (%s, reverses %s), want (CARD_REFUND, reverses %s)", id, typ, reverses, capture)
			}
		}
	})

	t.Run("TestRefundBeyondCapture", func(t *testing.T) {
		card, _, capture := capturedCard(t, repo)
		if _, err := repo.Refund(ctx, uuid.New(), capture, money(t, "45.00")); err != nil {
			t.Fatalf("full Refund() = %v", err)
		}
		if _, err := repo.Refund(ctx, uuid.New(), capture, money(t, "0.01")); !errors.Is(err, domain.ErrRefundExceedsCapture) {
			t.Errorf("a further 0.01 = %v, want ErrRefundExceedsCapture", err)
		}
		requireAccount(t, repo, card, "0", "0", "100.00")

		_, _, other := capturedCard(t, repo)
		if _, err := repo.Refund(ctx, uuid.New(), other, money(t, "45.01")); !errors.Is(err, domain.ErrRefundExceedsCapture) {
			t.Errorf("45.01 of a 45.00 capture = %v, want ErrRefundExceedsCapture", err)
		}
	})

	t.Run("TestRefundReplay", func(t *testing.T) {
		_, _, capture := capturedCard(t, repo)
		id := uuid.New()
		if created, err := repo.Refund(ctx, id, capture, money(t, "45.00")); err != nil || !created {
			t.Fatalf("Refund() = (%v, %v)", created, err)
		}
		// Retried after the capture is fully refunded: the original, not "exceeds capture".
		if created, err := repo.Refund(ctx, id, capture, money(t, "45.00")); err != nil || created {
			t.Fatalf("replay Refund() = (created %v, err %v), want (false, nil)", created, err)
		}
		if _, err := repo.Refund(ctx, id, capture, money(t, "44.00")); !errors.Is(err, domain.ErrHoldConflict) {
			t.Errorf("same id, other amount = %v, want ErrHoldConflict", err)
		}
		_, _, otherCapture := capturedCard(t, repo)
		if _, err := repo.Refund(ctx, id, otherCapture, money(t, "45.00")); !errors.Is(err, domain.ErrHoldConflict) {
			t.Errorf("same id, other capture = %v, want ErrHoldConflict", err)
		}
		var n int
		if err := pool.QueryRow(ctx, "SELECT count(*) FROM ledger_db.ledger_transactions WHERE id = $1", id).Scan(&n); err != nil || n != 1 {
			t.Errorf("transactions with the refund id = %d (err %v), want 1", n, err)
		}
	})

	t.Run("TestRefundIDUsedByAnotherTransaction", func(t *testing.T) {
		_, _, capture := capturedCard(t, repo)
		if _, err := repo.Refund(ctx, capture, capture, money(t, "5.00")); !errors.Is(err, domain.ErrHoldConflict) {
			t.Errorf("refund id = the capture's id = %v, want ErrHoldConflict", err)
		}
	})

	t.Run("TestRefundOfNonCapture", func(t *testing.T) {
		wallet := uuid.New()
		seedAccountBalance(t, pool, wallet, "50.00")
		transfer := newBalancedTransfer(wallet, uuid.New(), "10.00")
		if err := repo.Post(ctx, transfer); err != nil {
			t.Fatalf("Post() = %v", err)
		}
		for name, id := range map[string]uuid.UUID{"a transfer": transfer.ID, "an unknown id": uuid.New()} {
			if _, err := repo.Refund(ctx, uuid.New(), id, money(t, "1.00")); !errors.Is(err, domain.ErrNotACapture) {
				t.Errorf("refund of %s = %v, want ErrNotACapture", name, err)
			}
		}
		// A refund is not a capture either.
		_, _, capture := capturedCard(t, repo)
		refund := uuid.New()
		if _, err := repo.Refund(ctx, refund, capture, money(t, "1.00")); err != nil {
			t.Fatalf("Refund() = %v", err)
		}
		if _, err := repo.Refund(ctx, uuid.New(), refund, money(t, "1.00")); !errors.Is(err, domain.ErrNotACapture) {
			t.Errorf("refund of a refund = %v, want ErrNotACapture", err)
		}
	})

	t.Run("TestRefundMerchantWithoutFunds", func(t *testing.T) {
		card, merchant, capture := capturedCard(t, repo)
		if err := repo.Post(ctx, newBalancedTransfer(merchant, uuid.New(), "40.00")); err != nil {
			t.Fatalf("merchant payout = %v", err)
		}
		_, err := repo.Refund(ctx, uuid.New(), capture, money(t, "10.00"))
		var insufficient domain.ErrInsufficientFunds
		if !errors.As(err, &insufficient) || insufficient.AccountID != merchant {
			t.Fatalf("Refund() = %v, want ErrInsufficientFunds for the merchant", err)
		}
		requireAccount(t, repo, card, "-45.00", "0", "55.00")
		if _, err := repo.Refund(ctx, uuid.New(), capture, money(t, "5.00")); err != nil {
			t.Errorf("Refund(5.00) = %v, want nil (exactly what the merchant has)", err)
		}
	})

	t.Run("HTTP/Refund", func(t *testing.T) {
		gin.SetMode(gin.TestMode)
		router := gin.New()
		handler.RegisterRoutes(router, pool,
			handler.NewPostingHandler(service.NewPostingService(repo)),
			handler.NewReconciliationHandler(nil),
			handler.NewCardHandler(service.NewCardService(repo)))
		refund := func(body map[string]any) (int, map[string]any) {
			raw, _ := json.Marshal(body)
			req := httptest.NewRequest(http.MethodPost, "/ledger/refunds", bytes.NewReader(raw))
			req.Header.Set("Content-Type", "application/json")
			w := httptest.NewRecorder()
			router.ServeHTTP(w, req)
			var got map[string]any
			_ = json.Unmarshal(w.Body.Bytes(), &got)
			return w.Code, got
		}
		_, _, capture := capturedCard(t, repo)
		id := uuid.New()

		code, got := refund(map[string]any{"transactionId": id, "captureTransactionId": capture, "amount": "20.00"})
		if code != http.StatusCreated || got["type"] != "CARD_REFUND" {
			t.Fatalf("refund = %d %v, want 201 CARD_REFUND", code, got)
		}
		if code, _ := refund(map[string]any{"transactionId": id, "captureTransactionId": capture, "amount": "20.00"}); code != http.StatusOK {
			t.Errorf("replay = %d, want 200", code)
		}
		if code, got := refund(map[string]any{"transactionId": id, "captureTransactionId": capture, "amount": "21.00"}); code != http.StatusConflict || got["code"] != "HOLD_CONFLICT" {
			t.Errorf("conflict = %d %v, want 409 HOLD_CONFLICT", code, got)
		}
		if code, got := refund(map[string]any{"transactionId": uuid.New(), "captureTransactionId": capture, "amount": "25.01"}); code != http.StatusUnprocessableEntity || got["code"] != "REFUND_EXCEEDS_CAPTURE" {
			t.Errorf("too much = %d %v, want 422 REFUND_EXCEEDS_CAPTURE", code, got)
		}
		if code, got := refund(map[string]any{"transactionId": uuid.New(), "captureTransactionId": uuid.New(), "amount": "1.00"}); code != http.StatusUnprocessableEntity || got["code"] != "NOT_A_CAPTURE" {
			t.Errorf("not a capture = %d %v, want 422 NOT_A_CAPTURE", code, got)
		}
		if code, got := refund(map[string]any{"transactionId": uuid.New(), "captureTransactionId": capture, "amount": "-1.00"}); code != http.StatusUnprocessableEntity || got["code"] != "INVALID_AMOUNT" {
			t.Errorf("bad amount = %d %v, want 422 INVALID_AMOUNT", code, got)
		}
	})
}

func TestConcurrentRefundsNeverExceedCapture(t *testing.T) {
	_, appDSN := setupLedgerDBHighConcurrency(t)
	ctx := context.Background()
	pool := newHighConcurrencyPool(t, appDSN)
	repo := repository.NewPostingRepository(pool, testDailyCap, systemFundingAccountID)
	card, merchant, capture := capturedCard(t, repo)

	var ok, over, other atomic.Int32
	var wg sync.WaitGroup
	for range 10 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := repo.Refund(ctx, uuid.New(), capture, money(t, "10.00"))
			switch {
			case err == nil:
				ok.Add(1)
			case errors.Is(err, domain.ErrRefundExceedsCapture):
				over.Add(1)
			default:
				other.Add(1)
				t.Errorf("Refund() = %v", err)
			}
		}()
	}
	wg.Wait()

	if ok.Load() != 4 || over.Load() != 6 || other.Load() != 0 {
		t.Fatalf("succeeded %d, over %d, other %d; want 4, 6, 0", ok.Load(), over.Load(), other.Load())
	}
	requireAccount(t, repo, card, "-5.00", "0", "95.00")
	requireAccount(t, repo, merchant, "5.00", "0", "5.00")
}
