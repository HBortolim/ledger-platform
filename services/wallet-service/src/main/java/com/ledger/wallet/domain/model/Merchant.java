package com.ledger.wallet.domain.model;

import java.util.UUID;

/** A merchant. {@code id} is also the id of its ledger account. */
public record Merchant(UUID id, String name, String category) {}
