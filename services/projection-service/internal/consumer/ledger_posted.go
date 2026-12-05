package consumer

import (
	"context"
	"log/slog"
	"os"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/twmb/franz-go/pkg/kadm"
	"github.com/twmb/franz-go/pkg/kgo"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"

	"github.com/HBortolim/ledger-platform/services/projection-service/internal/config"
	"github.com/HBortolim/ledger-platform/services/projection-service/internal/metrics"
)

const ledgerPostedTopic = "ledger.posted.v1"

// applyRetryBackoff keeps a database outage from becoming a hot retry loop.
const applyRetryBackoff = time.Second

var tracer = otel.Tracer("github.com/HBortolim/ledger-platform/services/projection-service/internal/consumer")

// recordCarrier is extract-only; Set is a no-op.
type recordCarrier []kgo.RecordHeader

func (c recordCarrier) Get(key string) string {
	for _, h := range c {
		if h.Key == key {
			return string(h.Value)
		}
	}
	return ""
}

func (c recordCarrier) Set(string, string) {}

func (c recordCarrier) Keys() []string {
	keys := make([]string, len(c))
	for i, h := range c {
		keys[i] = h.Key
	}
	return keys
}

// LedgerPostedConsumer commits Kafka offsets only after the DB transaction commits
// (NFR-AVAIL-3). A failed apply stops its partition at that record (SPEC.md §9.9): a Kafka
// commit is a per-partition high-water mark, so committing a later record would lose it.
type LedgerPostedConsumer struct {
	pool         *pgxpool.Pool
	kafkaBrokers []string
	groupID      string
	alertAfter   time.Duration

	client *kgo.Client
	admin  *kadm.Client
}

func NewLedgerPostedConsumer(pool *pgxpool.Pool, cfg *config.Config) *LedgerPostedConsumer {
	return &LedgerPostedConsumer{
		pool:         pool,
		kafkaBrokers: cfg.KafkaBrokers,
		groupID:      cfg.KafkaGroupID,
		alertAfter:   cfg.PendingEntryAlertAfter,
	}
}

// Connect is separate from Run so tests can drive Tick deterministically.
func (c *LedgerPostedConsumer) Connect() error {
	cl, err := kgo.NewClient(
		kgo.SeedBrokers(c.kafkaBrokers...),
		kgo.ConsumerGroup(c.groupID),
		kgo.ConsumeTopics(ledgerPostedTopic),
		kgo.ConsumeResetOffset(kgo.NewOffset().AtStart()),
		kgo.DisableAutoCommit(),
		// Keeps a partition from being revoked between the poll and the SetOffsets rewind in Tick.
		kgo.BlockRebalanceOnPoll(),
	)
	if err != nil {
		return err
	}
	c.client = cl
	c.admin = kadm.NewClient(cl)
	return nil
}

func (c *LedgerPostedConsumer) Close() {
	if c.client != nil {
		c.client.Close()
	}
}

func (c *LedgerPostedConsumer) Run(ctx context.Context) {
	if err := c.Connect(); err != nil {
		slog.ErrorContext(ctx, "projection consumer: cannot create kafka client", slog.Any("error", err))
		os.Exit(1)
	}
	defer c.Close()

	go c.reportPendingLoop(ctx)

	slog.InfoContext(ctx, "projection consumer started")
	for {
		select {
		case <-ctx.Done():
			return
		default:
		}
		if err := c.Tick(ctx); err != nil {
			slog.ErrorContext(ctx, "projection consumer: tick failed", slog.Any("error", err))
		}
	}
}

// Tick runs one poll cycle. A partition whose apply fails is rewound to the failed record so the
// next poll redelivers it; other partitions carry on.
func (c *LedgerPostedConsumer) Tick(ctx context.Context) error {
	fetches := c.client.PollFetches(ctx)
	if fetches.IsClientClosed() {
		return nil
	}
	if ctx.Err() != nil {
		c.client.AllowRebalance()
		return nil
	}

	fetches.EachError(func(topic string, partition int32, err error) {
		slog.ErrorContext(ctx, "projection consumer: fetch error",
			slog.String("topic", topic), slog.Int("partition", int(partition)), slog.Any("error", err))
	})

	rewind := map[string]map[int32]kgo.EpochOffset{}
	fetches.EachPartition(func(p kgo.FetchTopicPartition) {
		if _, stopped := rewind[p.Topic][p.Partition]; stopped {
			return // a partition can appear in more than one fetch of a poll
		}
		for _, r := range p.Records {
			if c.applyRecord(ctx, r) {
				continue
			}
			if rewind[p.Topic] == nil {
				rewind[p.Topic] = map[int32]kgo.EpochOffset{}
			}
			rewind[p.Topic][p.Partition] = kgo.EpochOffset{Epoch: r.LeaderEpoch, Offset: r.Offset}
			return
		}
	})

	if len(rewind) == 0 {
		c.client.AllowRebalance()
		return nil
	}

	c.client.SetOffsets(rewind)
	c.client.AllowRebalance()
	for topic, partitions := range rewind {
		for partition, at := range partitions {
			slog.WarnContext(ctx, "projection consumer: partition stopped on a failed apply, will retry",
				slog.String("topic", topic), slog.Int("partition", int(partition)), slog.Int64("offset", at.Offset))
		}
	}
	select {
	case <-ctx.Done():
	case <-time.After(applyRetryBackoff):
	}
	return nil
}

// applyRecord reports whether the partition may move past r. An undecodable record is committed
// past as poison: it can never succeed, and a stuck partition is worse than a counted skip.
func (c *LedgerPostedConsumer) applyRecord(ctx context.Context, r *kgo.Record) bool {
	ctx = otel.GetTextMapPropagator().Extract(ctx, recordCarrier(r.Headers))
	ctx, span := tracer.Start(ctx, "projection apply",
		trace.WithSpanKind(trace.SpanKindConsumer),
		trace.WithAttributes(
			attribute.String("messaging.system", "kafka"),
			attribute.String("messaging.source.name", r.Topic),
			attribute.Int64("messaging.kafka.message.offset", r.Offset),
		))
	defer span.End()

	event, err := decodeLedgerPostedEvent(r.Value)
	if err != nil {
		slog.ErrorContext(ctx, "projection consumer: poison message",
			slog.String("topic", r.Topic),
			slog.Int("partition", int(r.Partition)),
			slog.Int64("offset", r.Offset),
			slog.Any("error", err))
		span.RecordError(err)
		span.SetStatus(codes.Error, "poison message")
		metrics.EventsProcessedTotal.WithLabelValues("error").Inc()
		if err := c.client.CommitRecords(ctx, r); err != nil {
			slog.ErrorContext(ctx, "projection consumer: commit past poison message failed", slog.Any("error", err))
		}
		return true
	}

	res, err := applyEvent(ctx, c.pool, event, c.groupID, r.Topic, r.Partition, r.Offset)
	if err != nil {
		slog.ErrorContext(ctx, "projection consumer: apply failed, will retry",
			slog.String("transaction_id", event.TransactionID.String()),
			slog.Any("error", err))
		span.RecordError(err)
		span.SetStatus(codes.Error, "apply failed")
		return false
	}
	slog.InfoContext(ctx, "projection consumer: apply succeeded",
		slog.String("transaction_id", event.TransactionID.String()),
		slog.String("result", res.Outcome),
		slog.Int64("offset", r.Offset))
	metrics.EventsProcessedTotal.WithLabelValues(res.Outcome).Inc()
	metrics.SeqGapsTotal.Add(float64(res.NewlyParked))
	if res.Touched {
		c.refreshPendingGauge(ctx)
	}

	lag := max(time.Since(event.OccurredAt).Seconds(), 0)
	metrics.LagSeconds.Observe(lag)
	metrics.LagMaxSeconds.Set(lag)

	// Safe to move on if this fails: a later commit covers it, and a redelivery is skipped by seq.
	if err := c.client.CommitRecords(ctx, r); err != nil {
		slog.ErrorContext(ctx, "projection consumer: commit offset failed",
			slog.String("transaction_id", event.TransactionID.String()),
			slog.Any("error", err))
		return true
	}

	c.reportConsumerLag(ctx, r.Topic, r.Partition)
	return true
}

// reportConsumerLag is best-effort: a failed lookup must never affect the apply path.
func (c *LedgerPostedConsumer) reportConsumerLag(ctx context.Context, topic string, partition int32) {
	lagCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()

	endOffsets, err := c.admin.ListEndOffsets(lagCtx, topic)
	if err != nil {
		return
	}
	end, ok := endOffsets.Lookup(topic, partition)
	if !ok || end.Offset < 0 {
		return
	}

	group, err := c.admin.FetchOffsets(lagCtx, c.groupID)
	if err != nil {
		return
	}
	committed, ok := group.Lookup(topic, partition)
	if !ok {
		return
	}

	lag := max(end.Offset-committed.At, 0)
	metrics.ConsumerLag.WithLabelValues(topic, strconv.FormatInt(int64(partition), 10)).Set(float64(lag))
}
