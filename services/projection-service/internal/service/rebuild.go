package service

import (
	"context"
	"log/slog"

	"github.com/google/uuid"

	"github.com/HBortolim/ledger-platform/services/projection-service/internal/domain"
	"github.com/HBortolim/ledger-platform/services/projection-service/internal/metrics"
)

type RebuildRepository interface {
	Rebuild(ctx context.Context, walletID uuid.UUID) (domain.RebuildResult, error)
}

type RebuildService struct {
	repo RebuildRepository
}

func NewRebuildService(repo RebuildRepository) *RebuildService {
	return &RebuildService{repo: repo}
}

func (s *RebuildService) Rebuild(ctx context.Context, walletID uuid.UUID) (domain.RebuildResult, error) {
	result, err := s.repo.Rebuild(ctx, walletID)
	if err != nil {
		metrics.RebuildsTotal.WithLabelValues("error").Inc()
		// The handler returns a generic 503, so this is the only record of the cause.
		slog.ErrorContext(ctx, "projection rebuild failed",
			slog.String("wallet_id", walletID.String()),
			slog.Any("error", err))
		return domain.RebuildResult{}, err
	}

	metrics.RebuildsTotal.WithLabelValues("ok").Inc()
	slog.InfoContext(ctx, "projection rebuilt from ledger",
		slog.String("wallet_id", result.WalletID.String()),
		slog.Int("entries_applied", result.EntriesApplied),
		slog.String("balance", result.Balance.StringFixed(2)))
	return result, nil
}
