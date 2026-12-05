package outbox

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/twmb/franz-go/pkg/kgo"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"

	"github.com/HBortolim/ledger-platform/services/ledger-service/internal/metrics"
)

const (
	pollInterval      = 100 * time.Millisecond
	retentionInterval = 24 * time.Hour
	batchSize         = 100
	produceTimeout    = 5 * time.Second
)

var tracer = otel.Tracer("github.com/HBortolim/ledger-platform/services/ledger-service/internal/outbox")

// Worker drains ledger_db.outbox rows to Kafka: exactly-once from the
// database's perspective, at-least-once from the consumer's.
type Worker struct {
	pool     *pgxpool.Pool
	producer *kgo.Client
}

func NewWorker(pool *pgxpool.Pool, producer *kgo.Client) *Worker {
	return &Worker{pool: pool, producer: producer}
}

// Run does not close the producer; the caller owns the kgo.Client.
func (w *Worker) Run(ctx context.Context) error {
	pollTicker := time.NewTicker(pollInterval)
	defer pollTicker.Stop()
	retentionTicker := time.NewTicker(retentionInterval)
	defer retentionTicker.Stop()

	for {
		select {
		case <-ctx.Done():
			return nil
		case <-pollTicker.C:
			if err := w.Poll(ctx); err != nil {
				slog.ErrorContext(ctx, "outbox poll failed", slog.Any("error", err))
			}
			w.reportDepth(ctx)
		case <-retentionTicker.C:
			if err := w.Sweep(ctx); err != nil {
				slog.ErrorContext(ctx, "outbox retention sweep failed", slog.Any("error", err))
			}
		}
	}
}

type outboxRow struct {
	id      int64
	topic   string
	key     string
	payload []byte
	headers []byte
}

// Poll is exported so tests can run a single tick deterministically.
func (w *Worker) Poll(ctx context.Context) error {
	dbtx, err := w.pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	defer dbtx.Rollback(ctx) //nolint:errcheck

	rows, err := dbtx.Query(ctx, `
		SELECT id, topic, key, payload, headers
		  FROM ledger_db.outbox
		 WHERE published_at IS NULL
		 ORDER BY id
		 LIMIT $1
		   FOR UPDATE SKIP LOCKED`, batchSize)
	if err != nil {
		return fmt.Errorf("select unpublished outbox rows: %w", err)
	}

	var batch []outboxRow
	for rows.Next() {
		var r outboxRow
		if err := rows.Scan(&r.id, &r.topic, &r.key, &r.payload, &r.headers); err != nil {
			rows.Close()
			return fmt.Errorf("scan outbox row: %w", err)
		}
		batch = append(batch, r)
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("iterate outbox rows: %w", err)
	}

	if len(batch) == 0 {
		return dbtx.Commit(ctx)
	}

	records := make([]*kgo.Record, 0, len(batch))
	produced := make([]outboxRow, 0, len(batch))
	spans := make([]trace.Span, 0, len(batch))
	for _, r := range batch {
		hdrs, err := decodeHeaders(r.headers)
		if err != nil {
			metrics.OutboxPublishFailures.WithLabelValues("serialization").Inc()
			slog.ErrorContext(ctx, "outbox row: decode headers failed",
				slog.Int64("outbox_id", r.id), slog.Any("error", err))
			continue
		}

		rowCtx := otel.GetTextMapPropagator().Extract(ctx, headerCarrier(hdrs))
		_, span := tracer.Start(rowCtx, "outbox publish",
			trace.WithSpanKind(trace.SpanKindProducer),
			trace.WithAttributes(
				attribute.String("messaging.system", "kafka"),
				attribute.String("messaging.destination.name", r.topic),
				attribute.Int64("outbox.row_id", r.id),
			))

		records = append(records, &kgo.Record{
			Topic:   r.topic,
			Key:     []byte(r.key),
			Value:   r.payload,
			Headers: hdrs,
		})
		produced = append(produced, r)
		spans = append(spans, span)
	}

	if len(records) == 0 {
		return dbtx.Commit(ctx)
	}

	// franz-go's idempotent producer retries forever; without this a Kafka outage would hold
	// the tick and its row locks indefinitely.
	produceCtx, produceCancel := context.WithTimeout(ctx, produceTimeout)
	defer produceCancel()
	results := w.producer.ProduceSync(produceCtx, records...)

	published := make([]int64, 0, len(records))
	for i, res := range results {
		if res.Err != nil {
			metrics.OutboxPublishFailures.WithLabelValues(classifyProduceErr(res.Err)).Inc()
			slog.ErrorContext(ctx, "outbox row: produce failed",
				slog.Int64("outbox_id", produced[i].id), slog.Any("error", res.Err))
			spans[i].RecordError(res.Err)
			spans[i].SetStatus(codes.Error, "produce failed")
			spans[i].End()
			continue
		}
		spans[i].End()
		published = append(published, produced[i].id)
	}

	if len(published) > 0 {
		if _, err := dbtx.Exec(ctx,
			`UPDATE ledger_db.outbox SET published_at = now() WHERE id = ANY($1)`,
			published,
		); err != nil {
			return fmt.Errorf("mark outbox rows published: %w", err)
		}
	}

	return dbtx.Commit(ctx)
}

// Sweep deletes published rows older than the 7-day retention window.
func (w *Worker) Sweep(ctx context.Context) error {
	tag, err := w.pool.Exec(ctx, `
		DELETE FROM ledger_db.outbox
		 WHERE published_at IS NOT NULL
		   AND published_at < now() - interval '7 days'`)
	if err != nil {
		return fmt.Errorf("outbox retention sweep: %w", err)
	}
	if n := tag.RowsAffected(); n > 0 {
		slog.InfoContext(ctx, "outbox retention sweep completed", slog.Int64("deleted_rows", n))
	}
	return nil
}

func (w *Worker) reportDepth(ctx context.Context) {
	var depth float64
	err := w.pool.QueryRow(ctx,
		`SELECT count(*) FROM ledger_db.outbox WHERE published_at IS NULL`,
	).Scan(&depth)
	if err != nil {
		slog.ErrorContext(ctx, "outbox depth query failed", slog.Any("error", err))
		return
	}
	metrics.OutboxDepth.Set(depth)
}

// classifyProduceErr returns a low-cardinality label, never raw error text.
func classifyProduceErr(err error) string {
	switch {
	case errors.Is(err, context.DeadlineExceeded), errors.Is(err, context.Canceled):
		return "timeout"
	case errors.Is(err, kgo.ErrRecordTimeout):
		return "timeout"
	default:
		return "kafka_unavailable"
	}
}
