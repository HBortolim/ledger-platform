package handler

import (
	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"go.opentelemetry.io/contrib/instrumentation/github.com/gin-gonic/gin/otelgin"
)

func RegisterRoutes(r *gin.Engine, pool *pgxpool.Pool, postingHandler *PostingHandler, reconciliationHandler *ReconciliationHandler, cardHandler *CardHandler) {
	hc := r.Group("/health")
	{
		hc.GET("/live", live)
		hc.GET("/ready", ready(pool))
	}

	r.GET("/metrics", gin.WrapH(promhttp.Handler()))

	traced := r.Group("", otelgin.Middleware("ledger-service"))

	v1 := traced.Group("/ledger")
	{
		v1.POST("/postings", postingHandler.PostPosting)
		v1.POST("/accounts", cardHandler.CreateAccount)
		v1.GET("/accounts/:id", cardHandler.GetAccount)
		v1.POST("/holds", cardHandler.Authorize)
		v1.GET("/holds/:id", cardHandler.GetHold)
		v1.POST("/holds/:id/void", cardHandler.Void)
		v1.POST("/holds/:id/capture", cardHandler.Capture)
		v1.POST("/refunds", cardHandler.Refund)
	}

	admin := traced.Group("/admin")
	{
		admin.GET("/ledger/transactions/:id", postingHandler.GetTransaction)
		admin.POST("/reconciliation/run", reconciliationHandler.Run)
	}
}
