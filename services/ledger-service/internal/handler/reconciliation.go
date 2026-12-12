package handler

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/HBortolim/ledger-platform/services/ledger-service/internal/domain"
)

type invariantFindingResponse struct {
	TransactionID string `json:"transactionId"`
	Net           string `json:"net"`
	EntryCount    int    `json:"entryCount"`
}

type invariantResponse struct {
	Clean        bool                       `json:"clean"`
	FindingCount int                        `json:"findingCount"`
	Truncated    bool                       `json:"truncated"`
	Findings     []invariantFindingResponse `json:"findings"`
}

type driftFindingResponse struct {
	WalletID  string `json:"walletId"`
	Kind      string `json:"kind"`
	Projected string `json:"projected"`
	Actual    string `json:"actual"`
}

type projectionResponse struct {
	Clean        bool                   `json:"clean"`
	FindingCount int                    `json:"findingCount"`
	Truncated    bool                   `json:"truncated"`
	Findings     []driftFindingResponse `json:"findings"`
}

type moneySupplyResponse struct {
	Clean       bool   `json:"clean"`
	LedgerClean bool   `json:"ledgerClean"`
	CachedClean bool   `json:"cachedClean"`
	LedgerTotal string `json:"ledgerTotal"`
	CachedTotal string `json:"cachedTotal"`
}

type belowMinimumFindingResponse struct {
	AccountID string `json:"accountId"`
	Balance   string `json:"balance"`
	Minimum   string `json:"minimum"`
}

type belowMinimumResponse struct {
	Clean        bool                          `json:"clean"`
	FindingCount int                           `json:"findingCount"`
	Truncated    bool                          `json:"truncated"`
	Findings     []belowMinimumFindingResponse `json:"findings"`
}

type captureFindingResponse struct {
	Kind          string  `json:"kind"`
	HoldID        *string `json:"holdId"`
	TransactionID *string `json:"transactionId"`
	HoldCaptured  string  `json:"holdCaptured"`
	LedgerAmount  string  `json:"ledgerAmount"`
}

type captureMismatchResponse struct {
	Clean        bool                     `json:"clean"`
	FindingCount int                      `json:"findingCount"`
	Truncated    bool                     `json:"truncated"`
	Findings     []captureFindingResponse `json:"findings"`
}

type reconciliationResponse struct {
	RanAt           time.Time               `json:"ranAt"`
	DurationMs      int64                   `json:"durationMs"`
	Clean           bool                    `json:"clean"`
	Invariant       invariantResponse       `json:"invariant"`
	Projection      projectionResponse      `json:"projection"`
	MoneySupply     moneySupplyResponse     `json:"moneySupply"`
	BelowMinimum    belowMinimumResponse    `json:"belowMinimum"`
	CaptureMismatch captureMismatchResponse `json:"captureMismatch"`
}

func renderReconciliation(r domain.ReconciliationReport) reconciliationResponse {
	inv := make([]invariantFindingResponse, 0, len(r.Invariant.Sample))
	for _, f := range r.Invariant.Sample {
		inv = append(inv, invariantFindingResponse{
			TransactionID: f.TransactionID.String(),
			Net:           f.Net.StringFixed(2),
			EntryCount:    f.EntryCount,
		})
	}
	drift := make([]driftFindingResponse, 0, len(r.Projection.Sample))
	for _, f := range r.Projection.Sample {
		drift = append(drift, driftFindingResponse{
			WalletID:  f.WalletID.String(),
			Kind:      string(f.Kind),
			Projected: f.Projected.StringFixed(2),
			Actual:    f.Actual.StringFixed(2),
		})
	}
	below := make([]belowMinimumFindingResponse, 0, len(r.BelowMinimum.Sample))
	for _, f := range r.BelowMinimum.Sample {
		below = append(below, belowMinimumFindingResponse{
			AccountID: f.AccountID.String(),
			Balance:   f.Balance.StringFixed(2),
			Minimum:   f.Minimum.StringFixed(2),
		})
	}
	captures := make([]captureFindingResponse, 0, len(r.CaptureMismatch.Sample))
	for _, f := range r.CaptureMismatch.Sample {
		item := captureFindingResponse{
			Kind:         string(f.Kind),
			HoldCaptured: f.HoldCaptured.StringFixed(2),
			LedgerAmount: f.LedgerAmount.StringFixed(2),
		}
		if f.HoldID != nil {
			id := f.HoldID.String()
			item.HoldID = &id
		}
		if f.Kind != domain.HoldWithoutCapture {
			id := f.TransactionID.String()
			item.TransactionID = &id
		}
		captures = append(captures, item)
	}
	return reconciliationResponse{
		RanAt:      r.RanAt,
		DurationMs: r.Duration.Milliseconds(),
		Clean:      r.Clean(),
		Invariant: invariantResponse{
			Clean: r.Invariant.Clean(), FindingCount: r.Invariant.Total,
			Truncated: r.Invariant.Truncated(), Findings: inv,
		},
		Projection: projectionResponse{
			Clean: r.Projection.Clean(), FindingCount: r.Projection.Total,
			Truncated: r.Projection.Truncated(), Findings: drift,
		},
		MoneySupply: moneySupplyResponse{
			Clean:       r.MoneySupply.Clean(),
			LedgerClean: r.MoneySupply.LedgerClean(),
			CachedClean: r.MoneySupply.CachedClean(),
			LedgerTotal: r.MoneySupply.LedgerTotal.StringFixed(2),
			CachedTotal: r.MoneySupply.CachedTotal.StringFixed(2),
		},
		BelowMinimum: belowMinimumResponse{
			Clean: r.BelowMinimum.Clean(), FindingCount: r.BelowMinimum.Total,
			Truncated: r.BelowMinimum.Truncated(), Findings: below,
		},
		CaptureMismatch: captureMismatchResponse{
			Clean: r.CaptureMismatch.Clean(), FindingCount: r.CaptureMismatch.Total,
			Truncated: r.CaptureMismatch.Truncated(), Findings: captures,
		},
	}
}

type reconciliationService interface {
	Run(ctx context.Context) (domain.ReconciliationReport, error)
}

type ReconciliationHandler struct {
	svc reconciliationService
}

func NewReconciliationHandler(svc reconciliationService) *ReconciliationHandler {
	return &ReconciliationHandler{svc: svc}
}

// Run answers 200 even when drift is found: the pass still did its job.
func (h *ReconciliationHandler) Run(c *gin.Context) {
	report, err := h.svc.Run(c.Request.Context())
	if err != nil {
		var inProgress domain.ErrReconciliationInProgress
		if errors.As(err, &inProgress) {
			c.JSON(http.StatusConflict, errorResponse{Code: "RECONCILIATION_IN_PROGRESS", Message: inProgress.Error()})
			return
		}
		renderDBUnavailable(c)
		return
	}
	c.JSON(http.StatusOK, renderReconciliation(report))
}
