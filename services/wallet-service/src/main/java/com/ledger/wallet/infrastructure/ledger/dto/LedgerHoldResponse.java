package com.ledger.wallet.infrastructure.ledger.dto;

import java.time.Instant;
import java.util.UUID;

public record LedgerHoldResponse(
        UUID holdId,
        UUID cardAccountId,
        UUID merchantAccountId,
        String amount,
        String capturedAmount,
        String status,
        Instant expiresAt) {}
