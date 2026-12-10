package main

import (
	"context"
	"log/slog"
	"net/http"
	"os"

	"os/signal"
	"syscall"
	"time"

	"github.com/HBortolim/ledger-platform/services/projection-service/internal/config"
	"github.com/HBortolim/ledger-platform/services/projection-service/internal/consumer"
	"github.com/HBortolim/ledger-platform/services/projection-service/internal/handler"
	"github.com/HBortolim/ledger-platform/services/projection-service/internal/logging"
	"github.com/HBortolim/ledger-platform/services/projection-service/internal/observability"
	"github.com/HBortolim/ledger-platform/services/projection-service/internal/repository"
	"github.com/HBortolim/ledger-platform/services/projection-service/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgxpool"
)

func main() {
	logging.Setup("projection-service")

	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer cancel()

	shutdownTracing, err := observability.SetupTracing(ctx, "projection-service")
	if err != nil {
		slog.Error("cannot initialise tracing", slog.Any("error", err))
		os.Exit(1)
	}
	defer func() {
		flushCtx, flushCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer flushCancel()
		if err := shutdownTracing(flushCtx); err != nil {
			slog.Error("tracing shutdown error", slog.Any("error", err))
		}
	}()

	config, err := config.Load()
	if err != nil {
		slog.Error("failed to load config", slog.Any("error", err))
		os.Exit(1)
	}

	pool, err := pgxpool.New(ctx, config.DatabaseURL)
	if err != nil {
		slog.Error("cannot connect to database", slog.Any("error", err))
		os.Exit(1)
	}
	defer pool.Close()

	rebuildRepository := repository.NewRebuildRepository(pool)
	rebuildService := service.NewRebuildService(rebuildRepository)
	rebuildHandler := handler.NewRebuildHandler(rebuildService)

	gin.SetMode(gin.ReleaseMode) // debug mode prints plain-text lines among the JSON logs (NFR-OBS-1)
	router := gin.New()
	router.Use(gin.Recovery())
	handler.RegisterRoutes(router, pool, rebuildHandler)

	go func() {
		c := consumer.NewLedgerPostedConsumer(pool, config)
		c.Run(ctx)
	}()

	srv := &http.Server{
		Addr:    config.AppPort,
		Handler: router,
	}

	go func() {
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			slog.ErrorContext(ctx, "server error", slog.Any("error", err))
			os.Exit(1)
		}
	}()

	<-ctx.Done()
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		slog.ErrorContext(shutdownCtx, "shutdown error", slog.Any("error", err))
	}
}
