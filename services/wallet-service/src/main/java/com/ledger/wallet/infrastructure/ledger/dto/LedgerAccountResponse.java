package com.ledger.wallet.infrastructure.ledger.dto;

import java.util.UUID;

/** Money arrives as strings, exactly as the ledger formats it. {@code minimumBalance} and {@code available} may be null. */
public record LedgerAccountResponse(
        UUID accountId, String type, String balance, String minimumBalance, String held, String available) {}
