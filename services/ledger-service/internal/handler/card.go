package handler

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"github.com/HBortolim/ledger-platform/services/ledger-service/internal/domain"
	"github.com/HBortolim/ledger-platform/services/ledger-service/internal/service"
)

type cardService interface {
	CreateAccount(ctx context.Context, in service.CreateAccountInput) (bool, error)
	GetAccount(ctx context.Context, id uuid.UUID) (domain.Account, error)
	Authorize(ctx context.Context, in service.AuthorizeInput) (domain.Hold, bool, error)
	Void(ctx context.Context, holdID uuid.UUID) (domain.Hold, error)
	GetHold(ctx context.Context, holdID uuid.UUID) (domain.Hold, error)
	Capture(ctx context.Context, in service.CaptureInput) (domain.LedgerTransaction, bool, error)
	Refund(ctx context.Context, in service.RefundInput) (domain.LedgerTransaction, bool, error)
}

type CardHandler struct {
	svc cardService
}

func NewCardHandler(svc cardService) *CardHandler {
	return &CardHandler{svc: svc}
}

type createAccountRequest struct {
	AccountID   uuid.UUID `json:"accountId" binding:"required"`
	Type        string    `json:"type" binding:"required,oneof=CARD MERCHANT"`
	CreditLimit string    `json:"creditLimit"`
}

type accountResponse struct {
	AccountID      string  `json:"accountId"`
	Type           string  `json:"type"`
	Balance        string  `json:"balance"`
	MinimumBalance *string `json:"minimumBalance"`
	Held           string  `json:"held"`
	Available      *string `json:"available"`
}

func renderAccount(a domain.Account) accountResponse {
	out := accountResponse{
		AccountID: a.ID.String(),
		Type:      string(a.Type),
		Balance:   a.Balance.StringFixed(2),
		Held:      a.Held.StringFixed(2),
	}
	if a.MinBalance != nil {
		m := a.MinBalance.StringFixed(2)
		out.MinimumBalance = &m
	}
	if avail, ok := a.Available(); ok {
		s := avail.StringFixed(2)
		out.Available = &s
	}
	return out
}

func (h *CardHandler) CreateAccount(c *gin.Context) {
	var req createAccountRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusUnprocessableEntity, errorResponse{Code: "VALIDATION_ERROR", Message: err.Error()})
		return
	}
	created, err := h.svc.CreateAccount(c.Request.Context(), service.CreateAccountInput{
		AccountID:   req.AccountID,
		Type:        domain.AccountType(req.Type),
		CreditLimit: req.CreditLimit,
	})
	if err != nil {
		renderCardError(c, err)
		return
	}
	acc, err := h.svc.GetAccount(c.Request.Context(), req.AccountID)
	if err != nil {
		renderCardError(c, err)
		return
	}
	status := http.StatusOK
	if created {
		status = http.StatusCreated
	}
	c.JSON(status, renderAccount(acc))
}

func (h *CardHandler) GetAccount(c *gin.Context) {
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, errorResponse{Code: "INVALID_ID"})
		return
	}
	acc, err := h.svc.GetAccount(c.Request.Context(), id)
	if err != nil {
		renderCardError(c, err)
		return
	}
	c.JSON(http.StatusOK, renderAccount(acc))
}

type authorizeRequest struct {
	HoldID            uuid.UUID `json:"holdId" binding:"required"`
	CardAccountID     uuid.UUID `json:"cardAccountId" binding:"required"`
	MerchantAccountID uuid.UUID `json:"merchantAccountId" binding:"required"`
	Amount            string    `json:"amount" binding:"required"`
}

type holdResponse struct {
	HoldID            string    `json:"holdId"`
	CardAccountID     string    `json:"cardAccountId"`
	MerchantAccountID string    `json:"merchantAccountId"`
	Amount            string    `json:"amount"`
	CapturedAmount    string    `json:"capturedAmount"`
	Status            string    `json:"status"`
	ExpiresAt         time.Time `json:"expiresAt"`
}

func renderHold(h domain.Hold) holdResponse {
	return holdResponse{
		HoldID:            h.ID.String(),
		CardAccountID:     h.CardAccountID.String(),
		MerchantAccountID: h.MerchantAccountID.String(),
		Amount:            h.Amount.String(),
		CapturedAmount:    h.CapturedAmount.StringFixed(2),
		Status:            string(h.Status),
		ExpiresAt:         h.ExpiresAt,
	}
}

func (h *CardHandler) Authorize(c *gin.Context) {
	var req authorizeRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusUnprocessableEntity, errorResponse{Code: "VALIDATION_ERROR", Message: err.Error()})
		return
	}
	hold, created, err := h.svc.Authorize(c.Request.Context(), service.AuthorizeInput{
		HoldID:            req.HoldID,
		CardAccountID:     req.CardAccountID,
		MerchantAccountID: req.MerchantAccountID,
		Amount:            req.Amount,
	})
	if err != nil {
		renderCardError(c, err)
		return
	}
	status := http.StatusOK
	if created {
		status = http.StatusCreated
	}
	c.JSON(status, renderHold(hold))
}

func (h *CardHandler) GetHold(c *gin.Context) {
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, errorResponse{Code: "INVALID_ID"})
		return
	}
	hold, err := h.svc.GetHold(c.Request.Context(), id)
	if err != nil {
		renderCardError(c, err)
		return
	}
	c.JSON(http.StatusOK, renderHold(hold))
}

func (h *CardHandler) Void(c *gin.Context) {
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, errorResponse{Code: "INVALID_ID"})
		return
	}
	hold, err := h.svc.Void(c.Request.Context(), id)
	if err != nil {
		renderCardError(c, err)
		return
	}
	c.JSON(http.StatusOK, renderHold(hold))
}

type captureRequest struct {
	TransactionID uuid.UUID `json:"transactionId" binding:"required"`
	Amount        string    `json:"amount" binding:"required"`
}

func (h *CardHandler) Capture(c *gin.Context) {
	holdID, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, errorResponse{Code: "INVALID_ID"})
		return
	}
	var req captureRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusUnprocessableEntity, errorResponse{Code: "VALIDATION_ERROR", Message: err.Error()})
		return
	}
	tx, created, err := h.svc.Capture(c.Request.Context(), service.CaptureInput{
		HoldID: holdID, TransactionID: req.TransactionID, Amount: req.Amount,
	})
	if err != nil {
		renderCardError(c, err)
		return
	}
	status := http.StatusOK
	if created {
		status = http.StatusCreated
	}
	c.JSON(status, renderPosting(tx))
}

type refundRequest struct {
	TransactionID        uuid.UUID `json:"transactionId" binding:"required"`
	CaptureTransactionID uuid.UUID `json:"captureTransactionId" binding:"required"`
	Amount               string    `json:"amount" binding:"required"`
}

func (h *CardHandler) Refund(c *gin.Context) {
	var req refundRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusUnprocessableEntity, errorResponse{Code: "VALIDATION_ERROR", Message: err.Error()})
		return
	}
	tx, created, err := h.svc.Refund(c.Request.Context(), service.RefundInput{
		TransactionID: req.TransactionID, CaptureTransactionID: req.CaptureTransactionID, Amount: req.Amount,
	})
	if err != nil {
		renderCardError(c, err)
		return
	}
	status := http.StatusOK
	if created {
		status = http.StatusCreated
	}
	c.JSON(status, renderPosting(tx))
}

func renderCardError(c *gin.Context, err error) {
	var invalid domain.ErrInvalidAmount
	var credit domain.ErrInsufficientCredit
	var dailyCap domain.ErrDailyCapExceeded
	var funds domain.ErrInsufficientFunds
	switch {
	case errors.As(err, &funds):
		c.JSON(http.StatusUnprocessableEntity, errorResponse{Code: "INSUFFICIENT_FUNDS", Message: funds.Error()})
	case errors.Is(err, domain.ErrNotACapture):
		c.JSON(http.StatusUnprocessableEntity, errorResponse{Code: "NOT_A_CAPTURE", Message: err.Error()})
	case errors.Is(err, domain.ErrRefundExceedsCapture):
		c.JSON(http.StatusUnprocessableEntity, errorResponse{Code: "REFUND_EXCEEDS_CAPTURE", Message: err.Error()})
	case errors.As(err, &credit):
		c.JSON(http.StatusUnprocessableEntity, errorResponse{Code: "INSUFFICIENT_CREDIT", Message: credit.Error()})
	case errors.As(err, &dailyCap):
		c.JSON(http.StatusUnprocessableEntity, errorResponse{Code: "DAILY_LIMIT_EXCEEDED", Message: dailyCap.Error()})
	case errors.Is(err, domain.ErrHoldNotFound):
		c.JSON(http.StatusNotFound, errorResponse{Code: "HOLD_NOT_FOUND"})
	case errors.Is(err, domain.ErrHoldConflict):
		c.JSON(http.StatusConflict, errorResponse{Code: "HOLD_CONFLICT", Message: err.Error()})
	case errors.Is(err, domain.ErrHoldExpired):
		c.JSON(http.StatusUnprocessableEntity, errorResponse{Code: "HOLD_EXPIRED", Message: err.Error()})
	case errors.Is(err, domain.ErrCaptureExceedsHold):
		c.JSON(http.StatusUnprocessableEntity, errorResponse{Code: "CAPTURE_EXCEEDS_HOLD", Message: err.Error()})
	case errors.Is(err, domain.ErrHoldNotActive):
		c.JSON(http.StatusUnprocessableEntity, errorResponse{Code: "HOLD_NOT_ACTIVE", Message: err.Error()})
	case errors.As(err, &invalid):
		c.JSON(http.StatusUnprocessableEntity, errorResponse{Code: "INVALID_AMOUNT", Message: invalid.Error()})
	case errors.Is(err, domain.ErrAccountNotFound):
		c.JSON(http.StatusNotFound, errorResponse{Code: "ACCOUNT_NOT_FOUND"})
	case errors.Is(err, domain.ErrAccountConflict):
		c.JSON(http.StatusConflict, errorResponse{Code: "ACCOUNT_CONFLICT", Message: err.Error()})
	default:
		renderDBUnavailable(c)
	}
}
