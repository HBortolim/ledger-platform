package com.ledger.wallet.api.dto;

import com.ledger.wallet.application.usecase.WalletBalance;
import java.math.BigDecimal;
import java.time.Instant;
import java.util.UUID;

public record BalanceResponse(UUID walletId, BigDecimal balance, String currency, Instant asOf, boolean stale) {

    public static BalanceResponse from(WalletBalance balance) {
        return new BalanceResponse(
                balance.walletId(), balance.balance(), balance.currency(), balance.asOf(), balance.stale());
    }
}
