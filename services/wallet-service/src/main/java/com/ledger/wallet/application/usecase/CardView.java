package com.ledger.wallet.application.usecase;

import java.math.BigDecimal;
import java.util.UUID;

/** {@code owed} is what the user must pay back; {@code available} is credit left after what is held. */
public record CardView(
        UUID cardId, String currency, BigDecimal creditLimit, BigDecimal owed, BigDecimal held, BigDecimal available) {}
