package tests

import (
	"context"
	"testing"

	"github.com/golang-migrate/migrate/v4"
	_ "github.com/golang-migrate/migrate/v4/database/postgres"
	_ "github.com/golang-migrate/migrate/v4/source/file"
	"github.com/jackc/pgx/v5"
)

// Nothing else runs the .down.sql files. Down never drops the ledger_app role, so Up re-hits
// 0003's IF NOT EXISTS guard.
func TestLedgerMigrationsDownUpRoundTrip(t *testing.T) {
	ownerDSN, appDSN := setupLedgerDB(t)
	ctx := context.Background()

	m, err := migrate.New("file://../migrations", ownerDSN+"&x-migrations-table=ledger_schema_migrations")
	if err != nil {
		t.Fatalf("could not init migrate: %v", err)
	}

	if err := m.Down(); err != nil {
		t.Fatalf("m.Down() = error %v, want nil", err)
	}

	conn, err := pgx.Connect(ctx, ownerDSN)
	if err != nil {
		t.Fatalf("could not connect for assertions: %v", err)
	}
	var schemaCount int
	err = conn.QueryRow(ctx,
		"SELECT count(*) FROM information_schema.schemata WHERE schema_name = 'ledger_db'",
	).Scan(&schemaCount)
	if err := conn.Close(ctx); err != nil {
		t.Fatalf("could not close connection: %v", err)
	}
	if err != nil || schemaCount != 0 {
		t.Fatalf("expected ledger_db schema to be gone after Down, err=%v found=%d", err, schemaCount)
	}

	if err := m.Up(); err != nil {
		t.Fatalf("m.Up() after Down = error %v, want nil (should redo real work, not ErrNoChange)", err)
	}

	assertLedgerSchemaHealthy(t, ctx, ownerDSN, appDSN)
}
