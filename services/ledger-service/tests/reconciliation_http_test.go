package tests

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"github.com/HBortolim/ledger-platform/services/ledger-service/internal/handler"
	"github.com/HBortolim/ledger-platform/services/ledger-service/internal/repository"
	"github.com/HBortolim/ledger-platform/services/ledger-service/internal/service"
	"time"
)

type reconBody struct {
	Clean      bool `json:"clean"`
	Projection struct {
		Findings []struct {
			WalletID  string `json:"walletId"`
			Kind      string `json:"kind"`
			Projected string `json:"projected"`
			Actual    string `json:"actual"`
		} `json:"findings"`
	} `json:"projection"`
}

func TestReconciliationHTTP(t *testing.T) {
	f, _, _ := newReconFixture(t)

	svc := service.NewReconciliationService(f.repo, service.ReconciliationOptions{
		InvariantWindow: 2 * time.Hour,
		DriftGrace:      10 * time.Second,
		PassTimeout:     time.Minute,
	})
	gin.SetMode(gin.TestMode)
	router := gin.New()
	posting := handler.NewPostingHandler(service.NewPostingService(repository.NewPostingRepository(f.app, testDailyCap, systemFundingAccountID)))
	handler.RegisterRoutes(router, f.app, posting, handler.NewReconciliationHandler(svc),
		handler.NewCardHandler(service.NewCardService(repository.NewPostingRepository(f.app, testDailyCap, systemFundingAccountID))))

	run := func(t *testing.T) (int, reconBody) {
		t.Helper()
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/admin/reconciliation/run", nil))
		var body reconBody
		if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
			t.Fatalf("decode %q: %v", w.Body.String(), err)
		}
		return w.Code, body
	}

	wallet, counter := uuid.New(), systemFundingAccountID
	f.balancedTransfer(counter, wallet, "50.00", "1 hour")
	f.project(wallet, "50.00")
	f.project(counter, "-50.00")

	if code, body := run(t); code != http.StatusOK || !body.Clean {
		t.Fatalf("clean system: status=%d clean=%v, want 200/true", code, body.Clean)
	}

	f.project(wallet, "999.00") // corrupt the projection; its entry is an hour old
	code, body := run(t)
	if code != http.StatusOK || body.Clean || len(body.Projection.Findings) != 1 {
		t.Fatalf("drift: status=%d clean=%v findings=%d, want 200/false/1", code, body.Clean, len(body.Projection.Findings))
	}
	if g := body.Projection.Findings[0]; g.WalletID != wallet.String() || g.Projected != "999.00" || g.Actual != "50.00" || g.Kind != "MISMATCH" {
		t.Errorf("finding = %+v, want the corrupted wallet with both numbers", g)
	}

	f.project(wallet, "50.00") // repair
	if code, body := run(t); code != http.StatusOK || !body.Clean {
		t.Errorf("after repair: status=%d clean=%v, want 200/true", code, body.Clean)
	}
}

// The JSON names are the contract the admin tooling reads: belowMinimum and captureMismatch.
func TestReconciliationHTTP_CardChecks(t *testing.T) {
	f, _, _ := newReconFixture(t)
	svc := service.NewReconciliationService(f.repo, service.ReconciliationOptions{
		InvariantWindow: 2 * time.Hour, DriftGrace: 10 * time.Second, PassTimeout: time.Minute,
	})
	posting := repository.NewPostingRepository(f.app, testDailyCap, systemFundingAccountID)
	gin.SetMode(gin.TestMode)
	router := gin.New()
	handler.RegisterRoutes(router, f.app, handler.NewPostingHandler(service.NewPostingService(posting)),
		handler.NewReconciliationHandler(svc), handler.NewCardHandler(service.NewCardService(posting)))

	type body struct {
		Clean        bool `json:"clean"`
		BelowMinimum struct {
			Clean        bool `json:"clean"`
			FindingCount int  `json:"findingCount"`
			Findings     []struct {
				AccountID string `json:"accountId"`
				Balance   string `json:"balance"`
				Minimum   string `json:"minimum"`
			} `json:"findings"`
		} `json:"belowMinimum"`
		CaptureMismatch struct {
			Clean    bool `json:"clean"`
			Findings []struct {
				Kind          string  `json:"kind"`
				HoldID        *string `json:"holdId"`
				TransactionID *string `json:"transactionId"`
				HoldCaptured  string  `json:"holdCaptured"`
				LedgerAmount  string  `json:"ledgerAmount"`
			} `json:"findings"`
		} `json:"captureMismatch"`
	}
	run := func(t *testing.T) body {
		t.Helper()
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/admin/reconciliation/run", nil))
		if w.Code != http.StatusOK {
			t.Fatalf("status = %d, body %s", w.Code, w.Body.String())
		}
		var b body
		if err := json.Unmarshal(w.Body.Bytes(), &b); err != nil {
			t.Fatalf("decode %q: %v", w.Body.String(), err)
		}
		return b
	}

	card, _, holdID, captureTx := capturedCardFor(t, posting)
	f.project(card, "-45.00")
	if b := run(t); !b.BelowMinimum.Clean || !b.CaptureMismatch.Clean {
		t.Fatalf("healthy card reported findings: %+v", b)
	}

	f.exec(`UPDATE ledger_db.account_balances_locked SET balance = -100.01 WHERE account_id = $1`, card)
	f.exec(`UPDATE ledger_db.holds SET captured_amount = 44.00 WHERE id = $1`, holdID)
	b := run(t)
	if b.Clean || b.BelowMinimum.FindingCount != 1 || len(b.BelowMinimum.Findings) != 1 {
		t.Fatalf("below minimum = %+v, want one finding and an unclean report", b.BelowMinimum)
	}
	if g := b.BelowMinimum.Findings[0]; g.AccountID != card.String() || g.Balance != "-100.01" || g.Minimum != "-100.00" {
		t.Errorf("below-minimum finding = %+v", g)
	}
	if len(b.CaptureMismatch.Findings) != 1 {
		t.Fatalf("capture findings = %+v, want one", b.CaptureMismatch.Findings)
	}
	g := b.CaptureMismatch.Findings[0]
	if g.Kind != "AMOUNT_MISMATCH" || g.HoldID == nil || *g.HoldID != holdID.String() ||
		g.TransactionID == nil || *g.TransactionID != captureTx.String() || g.HoldCaptured != "44.00" || g.LedgerAmount != "45.00" {
		t.Errorf("capture finding = %+v", g)
	}
}

// capturedCardFor authorizes 60.00 on a fresh 100.00 card and captures 45.00 of it.
func capturedCardFor(t *testing.T, repo *repository.PostingRepository) (card, merchant, holdID, captureTx uuid.UUID) {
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
	return card, merchant, h.ID, captureTx
}
