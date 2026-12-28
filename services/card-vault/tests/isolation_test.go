package tests

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

const insufficientPrivilege = "42501"

// expectDenied runs one statement as a role and requires Postgres to refuse it for privileges.
func expectDenied(t *testing.T, dsn, label, statement string) {
	t.Helper()
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatalf("%s: connect: %v", label, err)
	}
	defer func() { _ = conn.Close(ctx) }()

	_, err = conn.Exec(ctx, statement)
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != insufficientPrivilege {
		t.Errorf("%s: %q gave %v, want permission denied (42501)", label, statement, err)
	}
}

// The vault's database is its protection: no other service role may read it, and the vault role may
// read nothing of the others'. Roles come from each service's own migrations.
func TestRoleIsolation(t *testing.T) {
	db := startPostgres(t)
	migrateUp(t, db, "../migrations", "vault_schema_migrations")
	migrateUp(t, db, "../../ledger-service/migrations", "ledger_schema_migrations")
	migrateUp(t, db, "../../projection-service/migrations", "projection_schema_migrations")

	// The Wallet Service's tables come from Flyway; one stand-in table is enough to test the grant.
	ctx := context.Background()
	owner, err := pgx.Connect(ctx, db.ownerDSN())
	if err != nil {
		t.Fatalf("connect as owner: %v", err)
	}
	defer func() { _ = owner.Close(ctx) }()
	if _, err := owner.Exec(ctx, `CREATE SCHEMA wallet_db; CREATE TABLE wallet_db.cards (id uuid);
		GRANT USAGE ON SCHEMA wallet_db TO wallet_app; GRANT SELECT ON wallet_db.cards TO wallet_app`); err != nil {
		t.Fatalf("create wallet stand-in: %v", err)
	}

	read := "SELECT count(*) FROM vault_db.cards"
	for _, role := range []string{"wallet_app", "ledger_app", "projection_app"} {
		expectDenied(t, db.dsn(role, role), role+" reading the vault", read)
	}

	vault := db.dsn("vault_app", "vault_app")
	expectDenied(t, vault, "vault_app reading the ledger", "SELECT count(*) FROM ledger_db.ledger_entries")
	expectDenied(t, vault, "vault_app reading the projection", "SELECT count(*) FROM projection_db.wallet_balances")
	expectDenied(t, vault, "vault_app reading the wallet", "SELECT count(*) FROM wallet_db.cards")
	expectDenied(t, vault, "vault_app updating a card", "UPDATE vault_db.cards SET last4 = '0000'")
	expectDenied(t, vault, "vault_app deleting a card", "DELETE FROM vault_db.cards")
	expectDenied(t, vault, "vault_app truncating cards", "TRUNCATE vault_db.cards")
}
