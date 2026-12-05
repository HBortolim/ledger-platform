package metrics

import (
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
)

// EventsProcessedTotal counts Kafka events, not ledger entries.
var EventsProcessedTotal = promauto.NewCounterVec(prometheus.CounterOpts{
	Name: "projection_events_processed_total",
	Help: "Total LEDGER_POSTED events processed by the projection consumer, labeled by outcome.",
}, []string{"result"})

// LagSeconds is deliberately not labeled per wallet (cardinality, SPEC.md §7.4).
var LagSeconds = promauto.NewHistogram(prometheus.HistogramOpts{
	Name:    "projection_lag_seconds",
	Help:    "Observed lag between a ledger entry's occurrence and its projection apply, across all wallets.",
	Buckets: []float64{.05, .1, .25, .5, 1, 2, 5, 10, 30},
})

var LagMaxSeconds = promauto.NewGauge(prometheus.GaugeOpts{
	Name: "projection_lag_max_seconds",
	Help: "Most recently observed projection lag, in seconds.",
})

var ConsumerLag = promauto.NewGaugeVec(prometheus.GaugeOpts{
	Name: "projection_consumer_lag",
	Help: "Kafka consumer lag (high watermark minus last committed offset) per topic/partition.",
}, []string{"topic", "partition"})

// PendingEntries rises briefly under normal reordering; it stays up when an entry was lost.
var PendingEntries = promauto.NewGauge(prometheus.GaugeOpts{
	Name: "projection_pending_entries",
	Help: "Ledger entries parked in pending_entries waiting for an earlier entry of the same wallet.",
})

var SeqGapsTotal = promauto.NewCounter(prometheus.CounterOpts{
	Name: "projection_seq_gaps_total",
	Help: "Entries parked because an earlier entry of the same wallet had not arrived.",
})

var RebuildsTotal = promauto.NewCounterVec(prometheus.CounterOpts{
	Name: "projection_rebuilds_total",
	Help: "Total projection rebuilds attempted from the ledger, labeled by outcome (ok, error).",
}, []string{"result"})

func init() {
	// Pre-create both series so increase() and absent() alerts work before the first rebuild.
	RebuildsTotal.WithLabelValues("ok")
	RebuildsTotal.WithLabelValues("error")
}
