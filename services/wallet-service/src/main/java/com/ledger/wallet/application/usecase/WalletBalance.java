package com.ledger.wallet.application.usecase;

import java.math.BigDecimal;
import java.time.Instant;
import java.util.UUID;

public record WalletBalance(UUID walletId, BigDecimal balance, String currency, Instant asOf, boolean stale) {}
