package com.ledger.wallet.api.dto;

import com.ledger.wallet.domain.model.Card;
import java.math.BigDecimal;
import java.util.UUID;

public record CardResponse(UUID cardId, BigDecimal creditLimit) {

    public static CardResponse from(Card card) {
        return new CardResponse(card.id(), card.creditLimit());
    }
}
