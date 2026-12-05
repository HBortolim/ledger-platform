package handler

import (
	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

func RegisterRoutes(r *gin.Engine, pool *pgxpool.Pool, rebuildHandler *RebuildHandler) {
	hc := r.Group("/health")
	{
		hc.GET("/live", live)
		hc.GET("/ready", ready(pool))
	}

	r.GET("/metrics", gin.WrapH(promhttp.Handler()))

	admin := r.Group("/admin/projections")
	{
		// Unauthenticated by design: the Wallet Service owns the admin gate and audit (ADR-0016).
		admin.POST("/:walletId/rebuild", rebuildHandler.Rebuild)
	}
}
