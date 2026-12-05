package com.ledger.wallet.infrastructure.projection.dto;

import java.math.BigDecimal;
import java.time.Instant;
import java.util.UUID;

public record RebuildResult(UUID walletId, BigDecimal balance, int entriesApplied, Instant rebuiltAt) {}
