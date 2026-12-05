package reconciliation

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/HBortolim/ledger-platform/services/ledger-service/internal/domain"
)

type runner interface {
	Run(ctx context.Context) (domain.ReconciliationReport, error)
}

type Scheduler struct {
	runner   runner
	interval time.Duration
}

func NewScheduler(r runner, interval time.Duration) *Scheduler {
	return &Scheduler{runner: r, interval: interval}
}

// Run never returns a pass failure: main's errgroup would then stop the HTTP server and
// outbox worker too.
func (s *Scheduler) Run(ctx context.Context) error {
	ticker := time.NewTicker(s.interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
			s.runOnce(ctx)
		}
	}
}

func (s *Scheduler) runOnce(ctx context.Context) {
	_, err := s.runner.Run(ctx)
	var inProgress domain.ErrReconciliationInProgress
	if errors.As(err, &inProgress) {
		slog.InfoContext(ctx, "scheduled reconciliation skipped: a pass is already running")
	}
}
