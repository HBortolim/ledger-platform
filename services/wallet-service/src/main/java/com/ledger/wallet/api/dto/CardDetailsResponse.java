package com.ledger.wallet.api.dto;

import com.ledger.wallet.application.usecase.CardView;
import java.math.BigDecimal;
import java.util.UUID;

public record CardDetailsResponse(
        UUID cardId, String currency, BigDecimal creditLimit, BigDecimal owed, BigDecimal held, BigDecimal available) {

    public static CardDetailsResponse from(CardView view) {
        return new CardDetailsResponse(
                view.cardId(), view.currency(), view.creditLimit(), view.owed(), view.held(), view.available());
    }
}
