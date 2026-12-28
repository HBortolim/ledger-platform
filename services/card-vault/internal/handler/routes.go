package handler

import (
	"log/slog"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"go.opentelemetry.io/contrib/instrumentation/github.com/gin-gonic/gin/otelgin"

	"github.com/HBortolim/ledger-platform/services/card-vault/internal/auth"
)

// NewRouter builds the vault's routes. Gin's own logger is not used: requestLog writes the method,
// the route template and the status, and never the body, the query or the Authorization header.
func NewRouter(pool *pgxpool.Pool, cards *CardHandler, verifier *auth.Verifier, serviceToken string, log *slog.Logger) *gin.Engine {
	gin.SetMode(gin.ReleaseMode)
	r := gin.New()
	r.Use(gin.Recovery(), requestLog(log))

	hc := r.Group("/health")
	hc.GET("/live", live)
	hc.GET("/ready", ready(pool))
	r.GET("/metrics", gin.WrapH(promhttp.Handler()))

	traced := r.Group("", otelgin.Middleware("card-vault"))
	vault := traced.Group("/vault")
	{
		// Internal: the Wallet Service, with the shared service token. Never routed to the public.
		vault.POST("/cards", RequireService(serviceToken), cards.Issue)
		// Browser-reachable: the owner reveals their own card.
		vault.GET("/cards/:cardId/reveal", Authenticate(verifier), RequireUser(), cards.Reveal)
	}
	return r
}

func requestLog(log *slog.Logger) gin.HandlerFunc {
	return func(c *gin.Context) {
		start := time.Now()
		c.Next()
		log.InfoContext(c.Request.Context(), "request",
			slog.String("method", c.Request.Method),
			slog.String("route", c.FullPath()),
			slog.Int("status", c.Writer.Status()),
			slog.Duration("duration", time.Since(start)),
		)
	}
}
