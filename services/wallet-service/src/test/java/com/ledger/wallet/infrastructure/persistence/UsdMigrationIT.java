package com.ledger.wallet.infrastructure.persistence;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertThrows;
import static org.junit.jupiter.api.Assertions.assertTrue;

import java.sql.Connection;
import java.sql.DriverManager;
import java.sql.SQLException;
import java.util.UUID;
import org.flywaydb.core.Flyway;
import org.flywaydb.core.api.FlywayException;
import org.flywaydb.core.api.configuration.FluentConfiguration;
import org.junit.jupiter.api.AfterEach;
import org.junit.jupiter.api.BeforeEach;
import org.junit.jupiter.api.Test;
import org.testcontainers.containers.PostgreSQLContainer;

class UsdMigrationIT {

    // One container per test: each needs a database no migration has touched.
    private PostgreSQLContainer<?> postgres;

    @BeforeEach
    void startPostgres() {
        postgres = new PostgreSQLContainer<>("postgres:19-alpine");
        postgres.start();
    }

    @AfterEach
    void stopPostgres() {
        postgres.stop();
    }

    @Test
    void failsWhenBrlWalletsExist() throws SQLException {
        flyway().target("3").load().migrate();
        insertWallet("BRL");

        FlywayException failure =
                assertThrows(FlywayException.class, () -> flyway().load().migrate());

        assertTrue(failure.getMessage().contains("make down && make up"), failure.getMessage());
        assertEquals(1, countWallets("BRL"));
    }

    @Test
    void allowsOnlyUsdAfterwards() throws SQLException {
        flyway().load().migrate();

        insertWallet("USD");
        SQLException rejected = assertThrows(SQLException.class, () -> insertWallet("BRL"));

        assertEquals("23514", rejected.getSQLState()); // check_violation
        assertEquals(1, countWallets("USD"));
    }

    private FluentConfiguration flyway() {
        return Flyway.configure()
                .dataSource(postgres.getJdbcUrl(), postgres.getUsername(), postgres.getPassword())
                .locations("classpath:db/migration")
                .schemas("wallet_db");
    }

    private void insertWallet(String currency) throws SQLException {
        try (Connection connection = connect();
                var insert = connection.prepareStatement(
                        "INSERT INTO wallet_db.wallets (id, owner_id, currency, status) VALUES (?, ?, ?, 'ACTIVE')")) {
            insert.setObject(1, UUID.randomUUID());
            insert.setObject(2, UUID.randomUUID());
            insert.setString(3, currency);
            insert.executeUpdate();
        }
    }

    private int countWallets(String currency) throws SQLException {
        try (Connection connection = connect();
                var count = connection.prepareStatement("SELECT count(*) FROM wallet_db.wallets WHERE currency = ?")) {
            count.setString(1, currency);
            try (var rows = count.executeQuery()) {
                rows.next();
                return rows.getInt(1);
            }
        }
    }

    private Connection connect() throws SQLException {
        return DriverManager.getConnection(postgres.getJdbcUrl(), postgres.getUsername(), postgres.getPassword());
    }
}
