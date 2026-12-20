package com.ledger.wallet.api.dto;

import com.ledger.wallet.api.annotation.ExactScale;
import com.ledger.wallet.application.command.AuthorizeCommand;
import jakarta.validation.constraints.DecimalMin;
import jakarta.validation.constraints.Digits;
import jakarta.validation.constraints.NotNull;
import java.math.BigDecimal;
import java.util.UUID;

public record AuthorizeRequest(
        @NotNull UUID cardId,
        @NotNull UUID merchantId,

        @NotNull @DecimalMin("0.01") @Digits(integer = 17, fraction = 2) @ExactScale(2)
        BigDecimal amount) {

    public AuthorizeCommand toCommand() {
        return new AuthorizeCommand(cardId, merchantId, amount);
    }
}
