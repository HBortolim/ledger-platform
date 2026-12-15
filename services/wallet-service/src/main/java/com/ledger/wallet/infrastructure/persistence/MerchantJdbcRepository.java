package com.ledger.wallet.infrastructure.persistence;

import com.ledger.wallet.application.usecase.MerchantRepository;
import com.ledger.wallet.domain.model.Merchant;
import java.util.List;
import java.util.UUID;
import org.springframework.jdbc.core.namedparam.NamedParameterJdbcTemplate;
import org.springframework.stereotype.Repository;

@Repository
public class MerchantJdbcRepository implements MerchantRepository {

    private final NamedParameterJdbcTemplate jdbc;

    public MerchantJdbcRepository(NamedParameterJdbcTemplate jdbc) {
        this.jdbc = jdbc;
    }

    @Override
    public List<Merchant> findAll() {
        return jdbc.query(
                "SELECT id, name, category FROM wallet_db.merchants ORDER BY id",
                (rs, i) ->
                        new Merchant(rs.getObject("id", UUID.class), rs.getString("name"), rs.getString("category")));
    }
}
