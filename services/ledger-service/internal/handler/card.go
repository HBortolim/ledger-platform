package handler

import (
	"context"
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"github.com/HBortolim/ledger-platform/services/ledger-service/internal/domain"
	"github.com/HBortolim/ledger-platform/services/ledger-service/internal/service"
)

type cardService interface {
	CreateAccount(ctx context.Context, in service.CreateAccountInput) (bool, error)
	GetAccount(ctx context.Context, id uuid.UUID) (domain.Account, error)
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

func renderCardError(c *gin.Context, err error) {
	var invalid domain.ErrInvalidAmount
	switch {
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
