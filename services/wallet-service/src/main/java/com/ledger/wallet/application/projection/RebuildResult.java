package com.ledger.wallet.application.projection;

import java.math.BigDecimal;
import java.time.Instant;
import java.util.UUID;

public record RebuildResult(UUID walletId, BigDecimal balance, int entriesApplied, Instant rebuiltAt) {}
