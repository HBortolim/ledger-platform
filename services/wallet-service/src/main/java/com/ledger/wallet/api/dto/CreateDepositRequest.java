package com.ledger.wallet.api.dto;

import com.ledger.wallet.api.annotation.ExactScale;
import com.ledger.wallet.application.command.DepositCommand;
import jakarta.validation.constraints.DecimalMin;
import jakarta.validation.constraints.Digits;
import jakarta.validation.constraints.NotNull;
import java.math.BigDecimal;
import java.util.UUID;

public record CreateDepositRequest(
        @NotNull UUID destinationWalletId,

        @NotNull @DecimalMin("0.01") @Digits(integer = 17, fraction = 2) @ExactScale(2)
        BigDecimal amount,

        String description) {

    public DepositCommand toCommand() {
        return new DepositCommand(destinationWalletId, amount, description);
    }
}
