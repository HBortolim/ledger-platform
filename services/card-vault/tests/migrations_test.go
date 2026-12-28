package tests

import (
	"context"
	"testing"

	"github.com/golang-migrate/migrate/v4"
	"github.com/jackc/pgx/v5"
)

// Nothing else runs the .down.sql files.
func TestVaultMigrationsDownUpRoundTrip(t *testing.T) {
	db := setupVaultDB(t)
	m, err := migrate.New("file://../migrations", db.ownerDSN()+"&x-migrations-table=vault_schema_migrations")
	if err != nil {
		t.Fatalf("could not init migrate: %v", err)
	}
	if err := m.Down(); err != nil {
		t.Fatalf("m.Down() = %v, want nil", err)
	}
	if err := m.Up(); err != nil {
		t.Fatalf("m.Up() after Down = %v, want nil", err)
	}

	ctx := context.Background()
	conn, err := pgx.Connect(ctx, db.dsn("vault_app", "vault_app"))
	if err != nil {
		t.Fatalf("connect as vault_app: %v", err)
	}
	defer func() { _ = conn.Close(ctx) }()
	var n int
	if err := conn.QueryRow(ctx, "SELECT count(*) FROM vault_db.cards").Scan(&n); err != nil {
		t.Fatalf("vault_app cannot read cards after the round trip: %v", err)
	}
}
