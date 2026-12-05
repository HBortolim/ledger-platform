package tests

import (
	"context"
	"testing"

	"github.com/golang-migrate/migrate/v4"
	_ "github.com/golang-migrate/migrate/v4/database/postgres"
	_ "github.com/golang-migrate/migrate/v4/source/file"
)

func TestLedgerMigrationsApplyCleanly(t *testing.T) {
	ownerDSN, appDSN := setupLedgerDB(t)
	ctx := context.Background()

	assertLedgerSchemaHealthy(t, ctx, ownerDSN, appDSN)

	// Re-running must be a no-op: the regression ADR-004 exists to prevent.
	m, err := migrate.New("file://../migrations", ownerDSN+"&x-migrations-table=ledger_schema_migrations")
	if err != nil {
		t.Fatalf("could not init migrate: %v", err)
	}
	if err := m.Up(); err != nil && err != migrate.ErrNoChange {
		t.Errorf("re-running migrations against an up-to-date schema should be a no-op, got: %v", err)
	}
}
