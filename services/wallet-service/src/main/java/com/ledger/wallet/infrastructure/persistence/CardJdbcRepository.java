package com.ledger.wallet.infrastructure.persistence;

import com.ledger.wallet.application.usecase.CardRepository;
import com.ledger.wallet.domain.model.Card;
import java.sql.ResultSet;
import java.sql.SQLException;
import java.sql.Timestamp;
import java.util.Optional;
import java.util.UUID;
import org.springframework.jdbc.core.namedparam.MapSqlParameterSource;
import org.springframework.jdbc.core.namedparam.NamedParameterJdbcTemplate;
import org.springframework.stereotype.Repository;

@Repository
public class CardJdbcRepository implements CardRepository {

    private static final String COLUMNS = "id, owner_id, credit_limit, created_at";

    private final NamedParameterJdbcTemplate jdbc;

    public CardJdbcRepository(NamedParameterJdbcTemplate jdbc) {
        this.jdbc = jdbc;
    }

    @Override
    public Optional<Card> findByOwner(UUID ownerId) {
        return jdbc
                .query(
                        "SELECT " + COLUMNS + " FROM wallet_db.cards WHERE owner_id = :ownerId",
                        new MapSqlParameterSource("ownerId", ownerId),
                        CardJdbcRepository::mapRow)
                .stream()
                .findFirst();
    }

    @Override
    public Optional<Card> findById(UUID cardId) {
        return jdbc
                .query(
                        "SELECT " + COLUMNS + " FROM wallet_db.cards WHERE id = :id",
                        new MapSqlParameterSource("id", cardId),
                        CardJdbcRepository::mapRow)
                .stream()
                .findFirst();
    }

    @Override
    public boolean insertIfAbsent(Card card) {
        int rows = jdbc.update(
                """
                INSERT INTO wallet_db.cards (id, owner_id, credit_limit, created_at)
                VALUES (:id, :ownerId, :limit, :createdAt)
                ON CONFLICT (owner_id) DO NOTHING
                """,
                new MapSqlParameterSource()
                        .addValue("id", card.id())
                        .addValue("ownerId", card.ownerId())
                        .addValue("limit", card.creditLimit())
                        .addValue("createdAt", Timestamp.from(card.createdAt())));
        return rows == 1;
    }

    private static Card mapRow(ResultSet rs, int rowNum) throws SQLException {
        return new Card(
                rs.getObject("id", UUID.class),
                rs.getObject("owner_id", UUID.class),
                rs.getBigDecimal("credit_limit"),
                rs.getTimestamp("created_at").toInstant());
    }
}
