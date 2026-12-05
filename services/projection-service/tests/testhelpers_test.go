package tests

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/golang-migrate/migrate/v4"
	_ "github.com/golang-migrate/migrate/v4/database/postgres"
	_ "github.com/golang-migrate/migrate/v4/source/file"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/ory/dockertest/v3"
	dc "github.com/ory/dockertest/v3/docker"
	"github.com/twmb/franz-go/pkg/kadm"
	"github.com/twmb/franz-go/pkg/kgo"
)

// setupProjectionDB returns the owner DSN and the restricted projection_app DSN the service runs as.
func setupProjectionDB(t *testing.T) (ownerDSN, appDSN string) {
	t.Helper()

	pool, err := dockertest.NewPool("")
	if err != nil {
		t.Fatalf("could not connect to docker: %v", err)
	}

	resource, err := pool.Run("postgres", "19-alpine", []string{
		"POSTGRES_USER=ledger",
		"POSTGRES_PASSWORD=ledger",
		"POSTGRES_DB=ledger",
	})
	if err != nil {
		t.Fatalf("could not start postgres container: %v", err)
	}
	t.Cleanup(func() {
		if err := pool.Purge(resource); err != nil {
			t.Logf("could not purge postgres container: %v", err)
		}
	})

	hostPort := resource.GetPort("5432/tcp")
	ownerDSN = fmt.Sprintf("postgres://ledger:ledger@localhost:%s/ledger?sslmode=disable", hostPort)
	appDSN = fmt.Sprintf("postgres://projection_app:projection_app@localhost:%s/ledger?sslmode=disable", hostPort)

	ctx := context.Background()
	if err := pool.Retry(func() error {
		conn, err := pgx.Connect(ctx, ownerDSN)
		if err != nil {
			return err
		}
		defer func() { _ = conn.Close(ctx) }()
		return conn.Ping(ctx)
	}); err != nil {
		t.Fatalf("postgres never became ready: %v", err)
	}

	// Must precede the migrations: 0004 GRANTs on ledger_db, which does not exist yet.
	seedLedgerSchema(t, ownerDSN)

	m, err := migrate.New("file://../migrations", ownerDSN+"&x-migrations-table=projection_schema_migrations")
	if err != nil {
		t.Fatalf("could not init migrate: %v", err)
	}
	if err := m.Up(); err != nil {
		t.Fatalf("migrations failed to apply: %v", err)
	}

	return ownerDSN, appDSN
}

// seedLedgerSchema stands in for the Ledger Service's migrations. It keeps their CHECK constraints
// so fixtures are no more permissive than production, and drops the unused FK.
func seedLedgerSchema(t *testing.T, ownerDSN string) {
	t.Helper()

	ctx := context.Background()
	conn, err := pgx.Connect(ctx, ownerDSN)
	if err != nil {
		t.Fatalf("seedLedgerSchema: connect as owner: %v", err)
	}
	defer func() { _ = conn.Close(ctx) }()

	for _, stmt := range []string{
		`CREATE SCHEMA IF NOT EXISTS ledger_db`,
		`CREATE TABLE IF NOT EXISTS ledger_db.ledger_entries (
			id              UUID PRIMARY KEY,
			transaction_id  UUID NOT NULL,
			account_id      UUID NOT NULL,
			entry_type      VARCHAR(8) NOT NULL CHECK (entry_type IN ('DEBIT','CREDIT')),
			amount          NUMERIC(19, 2) NOT NULL CHECK (amount > 0),
			seq             BIGINT NOT NULL,
			created_at      TIMESTAMPTZ NOT NULL DEFAULT now()
		)`,
	} {
		if _, err := conn.Exec(ctx, stmt); err != nil {
			t.Fatalf("seedLedgerSchema: %v", err)
		}
	}
}

// setupKafka binds a fixed host port: KRaft's advertised listener must be known at boot.
func setupKafka(t *testing.T) (bootstrap string) {
	t.Helper()

	pool, err := dockertest.NewPool("")
	if err != nil {
		t.Fatalf("could not connect to docker: %v", err)
	}

	const hostPort = "19093"
	bootstrap = "localhost:" + hostPort

	resource, err := pool.RunWithOptions(&dockertest.RunOptions{
		Repository: "apache/kafka",
		Tag:        "3.9.1",
		Env: []string{
			"KAFKA_NODE_ID=1",
			"KAFKA_PROCESS_ROLES=broker,controller",
			"KAFKA_LISTENER_SECURITY_PROTOCOL_MAP=CONTROLLER:PLAINTEXT,PLAINTEXT:PLAINTEXT",
			"KAFKA_LISTENERS=PLAINTEXT://0.0.0.0:9092,CONTROLLER://0.0.0.0:9093",
			"KAFKA_ADVERTISED_LISTENERS=PLAINTEXT://" + bootstrap,
			"KAFKA_CONTROLLER_LISTENER_NAMES=CONTROLLER",
			"KAFKA_INTER_BROKER_LISTENER_NAME=PLAINTEXT",
			"KAFKA_CONTROLLER_QUORUM_VOTERS=1@localhost:9093",
			"KAFKA_OFFSETS_TOPIC_REPLICATION_FACTOR=1",
			"KAFKA_TRANSACTION_STATE_LOG_REPLICATION_FACTOR=1",
			"KAFKA_TRANSACTION_STATE_LOG_MIN_ISR=1",
			"KAFKA_AUTO_CREATE_TOPICS_ENABLE=true",
			"CLUSTER_ID=MkU3OEVBNTcwNTJENDM2Qk",
		},
		ExposedPorts: []string{"9092/tcp"},
		PortBindings: map[dc.Port][]dc.PortBinding{
			"9092/tcp": {{HostIP: "0.0.0.0", HostPort: hostPort}},
		},
	})
	if err != nil {
		t.Fatalf("could not start kafka container: %v", err)
	}
	t.Cleanup(func() {
		if err := pool.Purge(resource); err != nil {
			t.Logf("could not purge kafka container: %v", err)
		}
	})

	pool.MaxWait = 60 * time.Second
	if err := pool.Retry(func() error {
		cl, err := kgo.NewClient(kgo.SeedBrokers(bootstrap))
		if err != nil {
			return err
		}
		defer cl.Close()
		pingCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		return cl.Ping(pingCtx)
	}); err != nil {
		t.Fatalf("kafka never became ready: %v", err)
	}

	adminCl, err := kgo.NewClient(kgo.SeedBrokers(bootstrap))
	if err != nil {
		t.Fatalf("kgo.NewClient() (admin) = error %v, want nil", err)
	}
	defer adminCl.Close()
	admin := kadm.NewClient(adminCl)
	createCtx, createCancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer createCancel()
	if _, err := admin.CreateTopics(createCtx, 1, 1, nil, "ledger.posted.v1"); err != nil {
		t.Fatalf("could not create test topic: %v", err)
	}

	return bootstrap
}

func connectPool(t *testing.T, dsn string) *pgxpool.Pool {
	t.Helper()
	pool, err := pgxpool.New(context.Background(), dsn)
	if err != nil {
		t.Fatalf("pgxpool.New() = error %v, want nil", err)
	}
	t.Cleanup(pool.Close)
	return pool
}

type entryFixture struct {
	EntryID   uuid.UUID
	AccountID uuid.UUID
	EntryType string
	Amount    string
	// Seq zero means "the next number for this account".
	Seq int64
	// V1 sends a schemaVersion 1 event, with no seq.
	V1 bool
}

var (
	autoSeqMu sync.Mutex
	autoSeq   = map[uuid.UUID]int64{}
)

func nextAutoSeq(account uuid.UUID) int64 {
	autoSeqMu.Lock()
	defer autoSeqMu.Unlock()
	autoSeq[account]++
	return autoSeq[account]
}

func produceLedgerPosted(t *testing.T, bootstrap string, transactionID uuid.UUID, occurredAt time.Time, entries []entryFixture, traceparent string) {
	t.Helper()
	produceRecord(t, bootstrap, &kgo.Record{
		Topic:   "ledger.posted.v1",
		Key:     []byte(transactionID.String()),
		Value:   ledgerPostedBody(t, transactionID, occurredAt, entries),
		Headers: traceHeaders(traceparent),
	}, false)
}

func ledgerPostedBody(t *testing.T, transactionID uuid.UUID, occurredAt time.Time, entries []entryFixture) []byte {
	t.Helper()
	type entryPayload struct {
		EntryID   uuid.UUID `json:"entryId"`
		AccountID uuid.UUID `json:"accountId"`
		EntryType string    `json:"entryType"`
		Amount    string    `json:"amount"`
		Seq       int64     `json:"seq"`
	}
	type payload struct {
		SchemaVersion   int            `json:"schemaVersion"`
		EventID         uuid.UUID      `json:"eventId"`
		EventType       string         `json:"eventType"`
		OccurredAt      time.Time      `json:"occurredAt"`
		TransactionID   uuid.UUID      `json:"transactionId"`
		TransactionType string         `json:"transactionType"`
		Entries         []entryPayload `json:"entries"`
	}

	schemaVersion := 2
	if len(entries) > 0 && entries[0].V1 {
		schemaVersion = 1
	}
	eps := make([]entryPayload, len(entries))
	for i, e := range entries {
		if e.V1 {
			e.Seq = 0
		} else if e.Seq == 0 {
			e.Seq = nextAutoSeq(e.AccountID)
		}
		eps[i] = entryPayload{EntryID: e.EntryID, AccountID: e.AccountID, EntryType: e.EntryType, Amount: e.Amount, Seq: e.Seq}
	}
	body, err := json.Marshal(payload{
		SchemaVersion:   schemaVersion,
		EventID:         uuid.New(),
		EventType:       "LEDGER_POSTED",
		OccurredAt:      occurredAt,
		TransactionID:   transactionID,
		TransactionType: "TRANSFER",
		Entries:         eps,
	})
	if err != nil {
		t.Fatalf("marshal ledger posted payload: %v", err)
	}
	return body
}

func produceLedgerPostedToPartition(t *testing.T, bootstrap string, partition int32, entries []entryFixture) {
	t.Helper()
	txID := uuid.New()
	produceRecord(t, bootstrap, &kgo.Record{
		Topic:     "ledger.posted.v1",
		Key:       []byte(txID.String()),
		Value:     ledgerPostedBody(t, txID, time.Now().UTC(), entries),
		Partition: partition,
	}, true)
}

func traceHeaders(traceparent string) []kgo.RecordHeader {
	if traceparent == "" {
		return nil
	}
	return []kgo.RecordHeader{{Key: "traceparent", Value: []byte(traceparent)}}
}

func produceRecord(t *testing.T, bootstrap string, rec *kgo.Record, manual bool) {
	t.Helper()
	opts := []kgo.Opt{kgo.SeedBrokers(bootstrap), kgo.ClientID("test-producer")}
	if manual {
		opts = append(opts, kgo.RecordPartitioner(kgo.ManualPartitioner()))
	}
	producer, err := kgo.NewClient(opts...)
	if err != nil {
		t.Fatalf("kgo.NewClient() (producer) = error %v, want nil", err)
	}
	defer producer.Close()

	produceCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	res := producer.ProduceSync(produceCtx, rec)
	if err := res.FirstErr(); err != nil {
		t.Fatalf("produce ledger posted message: %v", err)
	}
}
