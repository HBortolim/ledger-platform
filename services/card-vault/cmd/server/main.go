package main

import (
	"context"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/HBortolim/ledger-platform/services/card-vault/internal/auth"
	"github.com/HBortolim/ledger-platform/services/card-vault/internal/config"
	"github.com/HBortolim/ledger-platform/services/card-vault/internal/handler"
	"github.com/HBortolim/ledger-platform/services/card-vault/internal/logging"
	"github.com/HBortolim/ledger-platform/services/card-vault/internal/observability"
	"github.com/HBortolim/ledger-platform/services/card-vault/internal/repository"
	"github.com/HBortolim/ledger-platform/services/card-vault/internal/service"
)

func main() {
	log := logging.Setup("card-vault")

	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer cancel()

	shutdownTracing, err := observability.SetupTracing(ctx, "card-vault")
	if err != nil {
		log.Error("cannot initialise tracing", slog.Any("error", err))
		os.Exit(1)
	}
	defer func() {
		flushCtx, flushCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer flushCancel()
		if err := shutdownTracing(flushCtx); err != nil {
			log.Error("tracing shutdown error", slog.Any("error", err))
		}
	}()

	cfg, err := config.Load()
	if err != nil {
		log.Error("failed to load config", slog.Any("error", err))
		os.Exit(1)
	}
	verifier, err := auth.NewVerifier(cfg.JWTPublicKeyPath)
	if err != nil {
		log.Error("cannot load jwt public key", slog.Any("error", err))
		os.Exit(1)
	}
	pool, err := pgxpool.New(ctx, cfg.DatabaseURL)
	if err != nil {
		log.Error("cannot connect to database", slog.Any("error", err))
		os.Exit(1)
	}
	defer pool.Close()

	cards := handler.NewCardHandler(service.NewCardService(repository.NewCardRepository(pool), cfg.Keys, log), log)
	srv := &http.Server{
		Addr:              cfg.AppPort,
		Handler:           handler.NewRouter(pool, cards, verifier, cfg.ServiceToken, log),
		ReadHeaderTimeout: 5 * time.Second,
	}

	go func() {
		<-ctx.Done()
		shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer shutdownCancel()
		if err := srv.Shutdown(shutdownCtx); err != nil {
			log.ErrorContext(shutdownCtx, "shutdown error", slog.Any("error", err))
		}
	}()
	if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Error("server error", slog.Any("error", err))
		os.Exit(1)
	}
}
