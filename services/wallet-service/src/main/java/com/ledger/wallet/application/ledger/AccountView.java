package com.ledger.wallet.application.ledger;

import java.math.BigDecimal;
import java.util.UUID;

/** A ledger account as the ledger reports it. {@code minimumBalance} and {@code available} are null when there is no floor. */
public record AccountView(
        UUID accountId,
        String type,
        BigDecimal balance,
        BigDecimal minimumBalance,
        BigDecimal held,
        BigDecimal available) {}
