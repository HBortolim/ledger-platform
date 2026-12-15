package com.ledger.wallet.domain.model;

import java.math.BigDecimal;
import java.time.Instant;
import java.util.UUID;

/** A user's credit card. {@code id} is also the id of its ledger account. */
public record Card(UUID id, UUID ownerId, BigDecimal creditLimit, Instant createdAt) {}
