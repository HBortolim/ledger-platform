package handler

import (
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"github.com/HBortolim/ledger-platform/services/card-vault/internal/auth"
	"github.com/HBortolim/ledger-platform/services/card-vault/internal/service"
)

const claimsKey = "claims"

// roleUser is the only role that may see or use a card: not admin, and not the agent.
const roleUser = "user"

type errorBody struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func fail(c *gin.Context, status int, code, message string) {
	c.AbortWithStatusJSON(status, errorBody{Code: code, Message: message})
}

type CardHandler struct {
	cards *service.CardService
	log   *slog.Logger
}

func NewCardHandler(cards *service.CardService, log *slog.Logger) *CardHandler {
	return &CardHandler{cards: cards, log: log}
}

// Authenticate checks the Bearer token. It never echoes the token or says why it failed.
func Authenticate(verifier *auth.Verifier) gin.HandlerFunc {
	return func(c *gin.Context) {
		header := c.GetHeader("Authorization")
		token, ok := strings.CutPrefix(header, "Bearer ")
		if !ok || token == "" {
			fail(c, http.StatusUnauthorized, "UNAUTHORIZED", "missing or invalid token")
			return
		}
		claims, err := verifier.Verify(token)
		if err != nil {
			fail(c, http.StatusUnauthorized, "UNAUTHORIZED", "missing or invalid token")
			return
		}
		c.Set(claimsKey, claims)
		c.Next()
	}
}

// ServiceTokenHeader carries the shared secret of the Wallet Service on the internal routes.
const ServiceTokenHeader = "X-Service-Token"

// RequireService guards the internal routes: only a caller that holds the shared secret (the Wallet
// Service) may issue a card. The comparison takes the same time whatever the guess.
func RequireService(token string) gin.HandlerFunc {
	want := sha256.Sum256([]byte(token))
	return func(c *gin.Context) {
		got := sha256.Sum256([]byte(c.GetHeader(ServiceTokenHeader)))
		if subtle.ConstantTimeCompare(want[:], got[:]) != 1 {
			fail(c, http.StatusUnauthorized, "UNAUTHORIZED", "missing or invalid service token")
			return
		}
		c.Next()
	}
}

// RequireUser refuses any role but a plain user.
func RequireUser() gin.HandlerFunc {
	return func(c *gin.Context) {
		claims := c.MustGet(claimsKey).(auth.Claims)
		if claims.Role != roleUser {
			fail(c, http.StatusForbidden, "FORBIDDEN", "this route is for card owners only")
			return
		}
		c.Next()
	}
}

type issueRequest struct {
	CardID  uuid.UUID `json:"cardId"`
	OwnerID uuid.UUID `json:"ownerId"`
}

type issueResponse struct {
	CardID      uuid.UUID `json:"cardId"`
	Last4       string    `json:"last4"`
	ExpiryMonth int       `json:"expiryMonth"`
	ExpiryYear  int       `json:"expiryYear"`
}

// Issue is internal: the Wallet Service calls it over the private network when a card is created.
func (h *CardHandler) Issue(c *gin.Context) {
	var req issueRequest
	if err := c.ShouldBindJSON(&req); err != nil || req.CardID == uuid.Nil || req.OwnerID == uuid.Nil {
		fail(c, http.StatusBadRequest, "INVALID_REQUEST", "cardId and ownerId must be UUIDs")
		return
	}
	issued, created, err := h.cards.Issue(c.Request.Context(), req.CardID, req.OwnerID)
	switch {
	case errors.Is(err, service.ErrOwnerConflict):
		fail(c, http.StatusConflict, "CARD_CONFLICT", "the card id or owner already has a different card")
		return
	case err != nil:
		h.log.ErrorContext(c.Request.Context(), "issue card failed", slog.Any("error", err))
		fail(c, http.StatusServiceUnavailable, "VAULT_UNAVAILABLE", "try again later")
		return
	}
	status := http.StatusOK
	if created {
		status = http.StatusCreated
	}
	c.JSON(status, issueResponse{issued.CardID, issued.Last4, issued.ExpiryMonth, issued.ExpiryYear})
}

type revealResponse struct {
	Number      string `json:"number"`
	ExpiryMonth int    `json:"expiryMonth"`
	ExpiryYear  int    `json:"expiryYear"`
	CVV         string `json:"cvv"`
}

// Reveal shows the owner their own card. The response must never be cached by a browser or proxy.
func (h *CardHandler) Reveal(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	c.Header("Pragma", "no-cache")

	cardID, err := uuid.Parse(c.Param("cardId"))
	if err != nil {
		fail(c, http.StatusNotFound, "CARD_NOT_FOUND", "card not found")
		return
	}
	claims := c.MustGet(claimsKey).(auth.Claims)
	revealed, err := h.cards.Reveal(c.Request.Context(), cardID, claims.UserID)
	switch {
	case errors.Is(err, service.ErrNotFound):
		fail(c, http.StatusNotFound, "CARD_NOT_FOUND", "card not found")
		return
	case err != nil:
		h.log.ErrorContext(c.Request.Context(), "reveal card failed", slog.Any("error", err))
		fail(c, http.StatusServiceUnavailable, "VAULT_UNAVAILABLE", "try again later")
		return
	}
	c.JSON(http.StatusOK, revealResponse{revealed.Number, revealed.ExpiryMonth, revealed.ExpiryYear, revealed.CVV})
}
