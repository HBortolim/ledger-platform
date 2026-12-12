package metrics

import (
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
)

// PostingsTotal status: posted, duplicate, rejected, error.
var PostingsTotal = promauto.NewCounterVec(prometheus.CounterOpts{
	Name: "ledger_postings_total",
	Help: "Total number of ledger posting attempts, labeled by transaction type and outcome.",
}, []string{"type", "status"})

var PostingDuration = promauto.NewHistogramVec(prometheus.HistogramOpts{
	Name: "ledger_posting_duration_seconds",
	Help: "Latency of PostingRepository.Post calls, labeled by transaction type.",
}, []string{"type"})

var OutboxDepth = promauto.NewGauge(prometheus.GaugeOpts{
	Name: "ledger_outbox_depth",
	Help: "Current count of unpublished ledger_db.outbox rows.",
})

var OutboxPublishFailures = promauto.NewCounterVec(prometheus.CounterOpts{
	Name: "ledger_outbox_publish_failures_total",
	Help: "Total outbox publish failures, labeled by reason.",
}, []string{"reason"})

var ReconciliationRunsTotal = promauto.NewCounterVec(prometheus.CounterOpts{
	Name: "ledger_reconciliation_runs_total",
	Help: "Total reconciliation passes, labeled by result (ok, drift, error).",
}, []string{"result"})

// ReconciliationDriftTotal keeps growing while drift persists: alert on increase(), not the value.
var ReconciliationDriftTotal = promauto.NewCounterVec(prometheus.CounterOpts{
	Name: "ledger_reconciliation_drift_total",
	Help: "Findings reported by drifting reconciliation passes, labeled by check (invariant, projection, money_supply, below_minimum, capture_mismatch).",
}, []string{"check"})

// ReconciliationLastSuccess only advances on a clean pass, so its age also grows under drift.
var ReconciliationLastSuccess = promauto.NewGauge(prometheus.GaugeOpts{
	Name: "ledger_reconciliation_last_success_timestamp",
	Help: "Unix timestamp of the last clean reconciliation pass.",
})

// ReconciliationDuration excludes the wait for the pass lock.
var ReconciliationDuration = promauto.NewHistogram(prometheus.HistogramOpts{
	Name: "ledger_reconciliation_duration_seconds",
	Help: "Wall-clock duration of a reconciliation pass.",
})

// Pre-create every label value so increase() and absent() alerts work before the first incident.
func init() {
	for _, r := range []string{"ok", "drift", "error"} {
		ReconciliationRunsTotal.WithLabelValues(r)
	}
	for _, c := range []string{"invariant", "projection", "money_supply", "below_minimum", "capture_mismatch"} {
		ReconciliationDriftTotal.WithLabelValues(c)
	}
}

// HoldsTotal operation: authorize, void. status: created, replay, rejected, error.
var HoldsTotal = promauto.NewCounterVec(prometheus.CounterOpts{
	Name: "ledger_holds_total",
	Help: "Total card hold operations, labeled by operation and outcome.",
}, []string{"operation", "status"})
