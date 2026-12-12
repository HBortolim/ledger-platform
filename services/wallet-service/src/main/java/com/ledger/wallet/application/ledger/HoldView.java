package com.ledger.wallet.application.ledger;

import java.math.BigDecimal;
import java.time.Instant;
import java.util.UUID;

public record HoldView(
        UUID holdId,
        UUID cardAccountId,
        UUID merchantAccountId,
        BigDecimal amount,
        BigDecimal capturedAmount,
        String status,
        Instant expiresAt) {}
