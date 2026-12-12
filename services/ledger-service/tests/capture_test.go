package tests

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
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

func money(t *testing.T, s string) domain.Money {
	t.Helper()
	m, err := domain.NewMoney(s)
	if err != nil {
		t.Fatalf("NewMoney(%q) = %v", s, err)
	}
	return m
}

func TestCapture(t *testing.T) {
	_, appDSN := setupLedgerDB(t)
	ctx := context.Background()

	pool, err := pgxpool.New(ctx, appDSN)
	if err != nil {
		t.Fatalf("pgxpool.New() = %v", err)
	}
	t.Cleanup(pool.Close)
	repo := repository.NewPostingRepository(pool, testDailyCap, systemFundingAccountID)

	count := func(query string, args ...any) int {
		t.Helper()
		var n int
		if err := pool.QueryRow(ctx, query, args...).Scan(&n); err != nil {
			t.Fatalf("%s: %v", query, err)
		}
		return n
	}
	authorize := func(t *testing.T, card, merchant uuid.UUID, amount string, ttl time.Duration) domain.Hold {
		t.Helper()
		h, _, err := repo.Authorize(ctx, newHold(t, card, merchant, amount), ttl)
		if err != nil {
			t.Fatalf("Authorize() = %v", err)
		}
		return h
	}

	t.Run("TestCapturePartial", func(t *testing.T) {
		card, merchant := newCardAndMerchant(t, repo, "100.00")
		h := authorize(t, card, merchant, "60.00", holdTTL)
		txID := uuid.New()

		created, err := repo.Capture(ctx, h.ID, txID, money(t, "45.00"))
		if err != nil || !created {
			t.Fatalf("Capture() = (%v, %v), want (true, nil)", created, err)
		}
		requireAccount(t, repo, card, "-45.00", "0", "55.00")
		requireAccount(t, repo, merchant, "45.00", "0", "45.00")

		got, err := repo.GetHold(ctx, h.ID)
		if err != nil || got.Status != domain.HoldCaptured || !got.CapturedAmount.Equal(dec("45.00")) ||
			got.CapturedTransactionID == nil || *got.CapturedTransactionID != txID {
			t.Errorf("hold = %+v (err %v), want CAPTURED 45.00 by %s", got, err, txID)
		}

		var payload struct {
			TransactionType string `json:"transactionType"`
		}
		var raw []byte
		if err := pool.QueryRow(ctx, "SELECT payload FROM ledger_db.outbox WHERE key = $1", txID.String()).Scan(&raw); err != nil {
			t.Fatalf("outbox row: %v", err)
		}
		_ = json.Unmarshal(raw, &payload)
		if payload.TransactionType != "CARD_CAPTURE" {
			t.Errorf("outbox transactionType = %q, want CARD_CAPTURE", payload.TransactionType)
		}
		if n := count("SELECT count(*) FROM ledger_db.outbox WHERE key = $1", txID.String()); n != 1 {
			t.Errorf("outbox rows = %d, want 1", n)
		}
	})

	t.Run("TestCaptureReplay", func(t *testing.T) { // TST-CARD-3
		card, merchant := newCardAndMerchant(t, repo, "100.00")
		h := authorize(t, card, merchant, "60.00", holdTTL)
		txID := uuid.New()

		if created, err := repo.Capture(ctx, h.ID, txID, money(t, "45.00")); err != nil || !created {
			t.Fatalf("first Capture() = (%v, %v)", created, err)
		}
		if created, err := repo.Capture(ctx, h.ID, txID, money(t, "45.00")); err != nil || created {
			t.Fatalf("replay Capture() = (created %v, err %v), want (false, nil)", created, err)
		}
		if n := count("SELECT count(*) FROM ledger_db.ledger_transactions WHERE id = $1", txID); n != 1 {
			t.Errorf("transactions = %d, want 1", n)
		}
		requireAccount(t, repo, card, "-45.00", "0", "55.00")

		if _, err := repo.Capture(ctx, h.ID, txID, money(t, "44.00")); !errors.Is(err, domain.ErrHoldConflict) {
			t.Errorf("same id, other amount = %v, want ErrHoldConflict", err)
		}
	})

	t.Run("TestCaptureTransactionIDUsedElsewhere", func(t *testing.T) {
		card, merchant := newCardAndMerchant(t, repo, "100.00")
		a := authorize(t, card, merchant, "10.00", holdTTL)
		b := authorize(t, card, merchant, "10.00", holdTTL)
		txID := uuid.New()
		if _, err := repo.Capture(ctx, a.ID, txID, money(t, "10.00")); err != nil {
			t.Fatalf("Capture(a) = %v", err)
		}
		if _, err := repo.Capture(ctx, b.ID, txID, money(t, "10.00")); !errors.Is(err, domain.ErrHoldConflict) {
			t.Errorf("another hold, same transaction id = %v, want ErrHoldConflict", err)
		}

		wallet := uuid.New()
		seedAccountBalance(t, pool, wallet, "5.00")
		transfer := newBalancedTransfer(wallet, uuid.New(), "1.00")
		if err := repo.Post(ctx, transfer); err != nil {
			t.Fatalf("Post() = %v", err)
		}
		if _, err := repo.Capture(ctx, b.ID, transfer.ID, money(t, "10.00")); !errors.Is(err, domain.ErrHoldConflict) {
			t.Errorf("transfer's id = %v, want ErrHoldConflict", err)
		}
		if got, _ := repo.GetHold(ctx, b.ID); got.Status != domain.HoldActive {
			t.Errorf("hold b = %s after rejected captures, want ACTIVE", got.Status)
		}
	})

	t.Run("TestCaptureTwiceWithNewID", func(t *testing.T) {
		card, merchant := newCardAndMerchant(t, repo, "100.00")
		h := authorize(t, card, merchant, "60.00", holdTTL)
		if _, err := repo.Capture(ctx, h.ID, uuid.New(), money(t, "20.00")); err != nil {
			t.Fatalf("Capture() = %v", err)
		}
		if _, err := repo.Capture(ctx, h.ID, uuid.New(), money(t, "20.00")); !errors.Is(err, domain.ErrHoldNotActive) {
			t.Errorf("second capture = %v, want ErrHoldNotActive", err)
		}
		requireAccount(t, repo, card, "-20.00", "0", "80.00")
	})

	t.Run("TestCaptureTooMuch", func(t *testing.T) {
		card, merchant := newCardAndMerchant(t, repo, "100.00")
		h := authorize(t, card, merchant, "60.00", holdTTL)
		if _, err := repo.Capture(ctx, h.ID, uuid.New(), money(t, "60.01")); !errors.Is(err, domain.ErrCaptureExceedsHold) {
			t.Fatalf("Capture(60.01) = %v, want ErrCaptureExceedsHold", err)
		}
		if _, err := repo.Capture(ctx, h.ID, uuid.New(), money(t, "60.00")); err != nil {
			t.Errorf("Capture(60.00) = %v, want nil (the hold is still active)", err)
		}
	})

	t.Run("TestCaptureVoidedHold", func(t *testing.T) {
		card, merchant := newCardAndMerchant(t, repo, "100.00")
		h := authorize(t, card, merchant, "60.00", holdTTL)
		if _, err := repo.Void(ctx, h.ID); err != nil {
			t.Fatalf("Void() = %v", err)
		}
		if _, err := repo.Capture(ctx, h.ID, uuid.New(), money(t, "10.00")); !errors.Is(err, domain.ErrHoldNotActive) {
			t.Errorf("Capture(voided) = %v, want ErrHoldNotActive", err)
		}
		if _, err := repo.Capture(ctx, uuid.New(), uuid.New(), money(t, "10.00")); !errors.Is(err, domain.ErrHoldNotFound) {
			t.Errorf("Capture(unknown) = %v, want ErrHoldNotFound", err)
		}
	})

	t.Run("TestCaptureExpired", func(t *testing.T) {
		card, merchant := newCardAndMerchant(t, repo, "100.00")
		h := authorize(t, card, merchant, "60.00", 30*time.Millisecond)
		time.Sleep(100 * time.Millisecond)
		if _, err := repo.Capture(ctx, h.ID, uuid.New(), money(t, "10.00")); !errors.Is(err, domain.ErrHoldExpired) {
			t.Fatalf("Capture(expired) = %v, want ErrHoldExpired", err)
		}
		requireAccount(t, repo, card, "0", "0", "100.00")
	})

	// now() is the transaction's start; a hold that expires while the capture waits for the card
	// lock must still be refused.
	t.Run("TestCaptureExpiringWhileWaitingForLock", func(t *testing.T) {
		card, merchant := newCardAndMerchant(t, repo, "100.00")
		h := authorize(t, card, merchant, "60.00", 300*time.Millisecond)

		blocker, err := pool.Begin(ctx)
		if err != nil {
			t.Fatalf("Begin() = %v", err)
		}
		defer blocker.Rollback(ctx) //nolint:errcheck
		if _, err := blocker.Exec(ctx, "SELECT 1 FROM ledger_db.account_balances_locked WHERE account_id = $1 FOR UPDATE", card); err != nil {
			t.Fatalf("lock card row: %v", err)
		}

		result := make(chan error, 1)
		go func() {
			_, err := repo.Capture(ctx, h.ID, uuid.New(), money(t, "10.00"))
			result <- err
		}()
		time.Sleep(600 * time.Millisecond)
		select {
		case err := <-result:
			t.Fatalf("Capture returned %v while the card row was still locked", err)
		default:
		}
		if err := blocker.Rollback(ctx); err != nil {
			t.Fatalf("release lock: %v", err)
		}
		if err := <-result; !errors.Is(err, domain.ErrHoldExpired) {
			t.Fatalf("Capture() = %v, want ErrHoldExpired", err)
		}
		requireAccount(t, repo, card, "0", "0", "100.00")
	})

	t.Run("TestCaptureVoidRace", func(t *testing.T) { // TST-CARD-2
		for i := range 20 {
			card, merchant := newCardAndMerchant(t, repo, "100.00")
			h := authorize(t, card, merchant, "60.00", holdTTL)

			var captureErr, voidErr error
			var wg sync.WaitGroup
			start := make(chan struct{})
			wg.Add(2)
			go func() {
				defer wg.Done()
				<-start
				_, captureErr = repo.Capture(ctx, h.ID, uuid.New(), money(t, "60.00"))
			}()
			go func() {
				defer wg.Done()
				<-start
				_, voidErr = repo.Void(ctx, h.ID)
			}()
			close(start)
			wg.Wait()

			captured, voided := captureErr == nil, voidErr == nil
			if captured == voided {
				t.Fatalf("iteration %d: capture err %v, void err %v; want exactly one to succeed", i, captureErr, voidErr)
			}
			if captured {
				requireAccount(t, repo, card, "-60.00", "0", "40.00")
				requireAccount(t, repo, merchant, "60.00", "0", "60.00")
			} else {
				requireAccount(t, repo, card, "0", "0", "100.00")
				requireAccount(t, repo, merchant, "0", "0", "0")
			}
		}
	})

	t.Run("TestCaptureIgnoresDailyCap", func(t *testing.T) {
		generous := repository.NewPostingRepository(pool, dec("50.00"), systemFundingAccountID)
		card, merchant := newCardAndMerchant(t, generous, "1000.00")
		h, _, err := generous.Authorize(ctx, newHold(t, card, merchant, "40.00"), holdTTL)
		if err != nil {
			t.Fatalf("Authorize() = %v", err)
		}
		tight := repository.NewPostingRepository(pool, dec("10.00"), systemFundingAccountID)
		if _, err := tight.Capture(ctx, h.ID, uuid.New(), money(t, "40.00")); err != nil {
			t.Errorf("Capture() under a lower cap = %v, want nil", err)
		}
	})

	t.Run("HTTP/Capture", func(t *testing.T) {
		gin.SetMode(gin.TestMode)
		router := gin.New()
		handler.RegisterRoutes(router, pool,
			handler.NewPostingHandler(service.NewPostingService(repo)),
			handler.NewReconciliationHandler(nil),
			handler.NewCardHandler(service.NewCardService(repo)))
		capture := func(holdID uuid.UUID, body map[string]any) (int, map[string]any) {
			raw, _ := json.Marshal(body)
			req := httptest.NewRequest(http.MethodPost, "/ledger/holds/"+holdID.String()+"/capture", bytes.NewReader(raw))
			req.Header.Set("Content-Type", "application/json")
			w := httptest.NewRecorder()
			router.ServeHTTP(w, req)
			var got map[string]any
			_ = json.Unmarshal(w.Body.Bytes(), &got)
			return w.Code, got
		}
		card, merchant := newCardAndMerchant(t, repo, "100.00")
		h := authorize(t, card, merchant, "60.00", holdTTL)
		tx := uuid.New()

		code, got := capture(h.ID, map[string]any{"transactionId": tx, "amount": "45.00"})
		entries, _ := got["entries"].([]any)
		if code != http.StatusCreated || got["type"] != "CARD_CAPTURE" || len(entries) != 2 {
			t.Fatalf("capture = %d %v, want 201 CARD_CAPTURE with 2 entries", code, got)
		}
		if code, _ := capture(h.ID, map[string]any{"transactionId": tx, "amount": "45.00"}); code != http.StatusOK {
			t.Errorf("replay = %d, want 200", code)
		}
		if code, got := capture(h.ID, map[string]any{"transactionId": tx, "amount": "46.00"}); code != http.StatusConflict || got["code"] != "HOLD_CONFLICT" {
			t.Errorf("conflict = %d %v, want 409 HOLD_CONFLICT", code, got)
		}
		if code, got := capture(h.ID, map[string]any{"transactionId": uuid.New(), "amount": "1.00"}); code != http.StatusUnprocessableEntity || got["code"] != "HOLD_NOT_ACTIVE" {
			t.Errorf("second capture = %d %v, want 422 HOLD_NOT_ACTIVE", code, got)
		}
		h2 := authorize(t, card, merchant, "10.00", holdTTL)
		if code, got := capture(h2.ID, map[string]any{"transactionId": uuid.New(), "amount": "10.01"}); code != http.StatusUnprocessableEntity || got["code"] != "CAPTURE_EXCEEDS_HOLD" {
			t.Errorf("too much = %d %v, want 422 CAPTURE_EXCEEDS_HOLD", code, got)
		}
		if code, got := capture(uuid.New(), map[string]any{"transactionId": uuid.New(), "amount": "1.00"}); code != http.StatusNotFound || got["code"] != "HOLD_NOT_FOUND" {
			t.Errorf("unknown = %d %v, want 404 HOLD_NOT_FOUND", code, got)
		}
		short := authorize(t, card, merchant, "5.00", 20*time.Millisecond)
		time.Sleep(80 * time.Millisecond)
		if code, got := capture(short.ID, map[string]any{"transactionId": uuid.New(), "amount": "5.00"}); code != http.StatusUnprocessableEntity || got["code"] != "HOLD_EXPIRED" {
			t.Errorf("expired = %d %v, want 422 HOLD_EXPIRED", code, got)
		}
	})
}
