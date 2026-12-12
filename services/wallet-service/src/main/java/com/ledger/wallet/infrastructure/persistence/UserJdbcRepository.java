package com.ledger.wallet.infrastructure.persistence;

import com.ledger.wallet.application.usecase.UserRepository;
import com.ledger.wallet.domain.model.User;
import java.util.Optional;
import java.util.UUID;
import org.springframework.jdbc.core.namedparam.MapSqlParameterSource;
import org.springframework.jdbc.core.namedparam.NamedParameterJdbcTemplate;
import org.springframework.stereotype.Repository;

@Repository
public class UserJdbcRepository implements UserRepository {

    private final NamedParameterJdbcTemplate jdbc;

    public UserJdbcRepository(NamedParameterJdbcTemplate jdbc) {
        this.jdbc = jdbc;
    }

    @Override
    public Optional<User> findByEmail(String email) {
        return jdbc
                .query(
                        "SELECT id, email, password_hash, role FROM wallet_db.users WHERE email = :email",
                        new MapSqlParameterSource("email", email),
                        (rs, i) -> new User(
                                rs.getObject("id", UUID.class),
                                rs.getString("email"),
                                rs.getString("password_hash"),
                                rs.getString("role")))
                .stream()
                .findFirst();
    }

    @Override
    public void insertIfAbsent(User user) {
        jdbc.update(
                """
                INSERT INTO wallet_db.users (id, email, password_hash, role)
                VALUES (:id, :email, :hash, :role)
                ON CONFLICT DO NOTHING
                """,
                new MapSqlParameterSource()
                        .addValue("id", user.id())
                        .addValue("email", user.email())
                        .addValue("hash", user.passwordHash())
                        .addValue("role", user.role()));
    }
}
