package service

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/HBortolim/ledger-platform/services/ledger-service/internal/domain"
	"github.com/HBortolim/ledger-platform/services/ledger-service/internal/metrics"
)

type ReconciliationRepository interface {
	UnbalancedTransactions(ctx context.Context, window time.Duration, limit int) (domain.InvariantFindings, error)
	ProjectionDrift(ctx context.Context, grace time.Duration, limit int) (domain.DriftFindings, error)
	MoneySupply(ctx context.Context) (domain.MoneySupply, error)
	BelowMinimum(ctx context.Context, limit int) (domain.BelowMinimumFindings, error)
	CaptureMismatches(ctx context.Context, limit int) (domain.CaptureFindings, error)

	AcquirePassLock(ctx context.Context) (release func(), acquired bool, err error)
}

type ReconciliationOptions struct {
	InvariantWindow time.Duration
	DriftGrace      time.Duration // check 2: entries younger than this are mid-flight, not drift
	PassTimeout     time.Duration // hard bound on one whole pass
}

type ReconciliationService struct {
	repo ReconciliationRepository
	opts ReconciliationOptions
}

func NewReconciliationService(repo ReconciliationRepository, opts ReconciliationOptions) *ReconciliationService {
	return &ReconciliationService{repo: repo, opts: opts}
}

// Run never mutates anything. On error the report is partial and must be ignored.
func (s *ReconciliationService) Run(ctx context.Context) (domain.ReconciliationReport, error) {
	ctx, cancel := context.WithTimeout(ctx, s.opts.PassTimeout)
	defer cancel()

	release, acquired, err := s.repo.AcquirePassLock(ctx)
	if err != nil {
		metrics.ReconciliationRunsTotal.WithLabelValues("error").Inc()
		slog.ErrorContext(ctx, "reconciliation failed", slog.Any("error", err))
		return domain.ReconciliationReport{}, fmt.Errorf("acquire reconciliation lock: %w", err)
	}
	if !acquired {
		return domain.ReconciliationReport{}, domain.ErrReconciliationInProgress{}
	}
	defer release()

	start := time.Now()
	report, err := s.runChecks(ctx)
	report.Duration = time.Since(start)
	metrics.ReconciliationDuration.Observe(report.Duration.Seconds())

	switch {
	case err != nil:
		metrics.ReconciliationRunsTotal.WithLabelValues("error").Inc()
		slog.ErrorContext(ctx, "reconciliation failed", slog.Any("error", err))
		return report, err
	case !report.Clean():
		metrics.ReconciliationRunsTotal.WithLabelValues("drift").Inc()
		s.countDrift(report)
		s.logDrift(ctx, report)
	default:
		metrics.ReconciliationRunsTotal.WithLabelValues("ok").Inc()
		metrics.ReconciliationLastSuccess.SetToCurrentTime()
		slog.InfoContext(ctx, "reconciliation clean", slog.Int64("duration_ms", report.Duration.Milliseconds()))
	}
	return report, nil
}

func (s *ReconciliationService) runChecks(ctx context.Context) (domain.ReconciliationReport, error) {
	report := domain.ReconciliationReport{RanAt: time.Now()}

	inv, err := s.repo.UnbalancedTransactions(ctx, s.opts.InvariantWindow, domain.MaxReportedFindings)
	if err != nil {
		return report, fmt.Errorf("invariant check: %w", err)
	}
	report.Invariant = inv

	drift, err := s.repo.ProjectionDrift(ctx, s.opts.DriftGrace, domain.MaxReportedFindings)
	if err != nil {
		return report, fmt.Errorf("projection check: %w", err)
	}
	report.Projection = drift

	supply, err := s.repo.MoneySupply(ctx)
	if err != nil {
		return report, fmt.Errorf("money supply check: %w", err)
	}
	report.MoneySupply = supply

	below, err := s.repo.BelowMinimum(ctx, domain.MaxReportedFindings)
	if err != nil {
		return report, fmt.Errorf("minimum balance check: %w", err)
	}
	report.BelowMinimum = below

	captures, err := s.repo.CaptureMismatches(ctx, domain.MaxReportedFindings)
	if err != nil {
		return report, fmt.Errorf("capture check: %w", err)
	}
	report.CaptureMismatch = captures

	return report, nil
}

// countDrift adds each check's true total, not the sample length.
func (s *ReconciliationService) countDrift(r domain.ReconciliationReport) {
	metrics.ReconciliationDriftTotal.WithLabelValues("invariant").Add(float64(r.Invariant.Total))
	metrics.ReconciliationDriftTotal.WithLabelValues("projection").Add(float64(r.Projection.Total))
	metrics.ReconciliationDriftTotal.WithLabelValues("money_supply").Add(float64(r.MoneySupply.UncleanCount()))
	metrics.ReconciliationDriftTotal.WithLabelValues("below_minimum").Add(float64(r.BelowMinimum.Total))
	metrics.ReconciliationDriftTotal.WithLabelValues("capture_mismatch").Add(float64(r.CaptureMismatch.Total))
}

func (s *ReconciliationService) logDrift(ctx context.Context, r domain.ReconciliationReport) {
	for _, f := range r.Invariant.Sample {
		slog.ErrorContext(ctx, "reconciliation drift: invariant",
			slog.String("check", "invariant"),
			slog.String("transaction_id", f.TransactionID.String()),
			slog.String("net", f.Net.String()),
			slog.Int("entry_count", f.EntryCount))
	}
	for _, f := range r.Projection.Sample {
		slog.ErrorContext(ctx, "reconciliation drift: projection",
			slog.String("check", "projection"),
			slog.String("wallet_id", f.WalletID.String()),
			slog.String("kind", string(f.Kind)),
			slog.String("projected", f.Projected.String()),
			slog.String("actual", f.Actual.String()))
	}
	if !r.MoneySupply.Clean() {
		slog.ErrorContext(ctx, "reconciliation drift: money_supply",
			slog.String("check", "money_supply"),
			slog.String("ledger_total", r.MoneySupply.LedgerTotal.String()),
			slog.String("cached_total", r.MoneySupply.CachedTotal.String()))
	}
	for _, f := range r.BelowMinimum.Sample {
		slog.ErrorContext(ctx, "reconciliation drift: below_minimum",
			slog.String("check", "below_minimum"),
			slog.String("account_id", f.AccountID.String()),
			slog.String("balance", f.Balance.String()),
			slog.String("minimum", f.Minimum.String()))
	}
	for _, f := range r.CaptureMismatch.Sample {
		holdID := ""
		if f.HoldID != nil {
			holdID = f.HoldID.String()
		}
		slog.ErrorContext(ctx, "reconciliation drift: capture_mismatch",
			slog.String("check", "capture_mismatch"),
			slog.String("kind", string(f.Kind)),
			slog.String("hold_id", holdID),
			slog.String("transaction_id", f.TransactionID.String()),
			slog.String("hold_captured", f.HoldCaptured.String()),
			slog.String("ledger_amount", f.LedgerAmount.String()))
	}
	slog.ErrorContext(ctx, "reconciliation drift detected",
		slog.Int("invariant_findings", r.Invariant.Total),
		slog.Bool("invariant_truncated", r.Invariant.Truncated()),
		slog.Int("projection_findings", r.Projection.Total),
		slog.Bool("projection_truncated", r.Projection.Truncated()),
		slog.Int("money_supply_unclean_totals", r.MoneySupply.UncleanCount()),
		slog.Int("below_minimum_findings", r.BelowMinimum.Total),
		slog.Bool("below_minimum_truncated", r.BelowMinimum.Truncated()),
		slog.Int("capture_mismatch_findings", r.CaptureMismatch.Total),
		slog.Bool("capture_mismatch_truncated", r.CaptureMismatch.Truncated()))
}
