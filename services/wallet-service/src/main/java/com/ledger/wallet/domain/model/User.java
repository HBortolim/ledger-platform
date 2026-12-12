package com.ledger.wallet.domain.model;

import java.util.UUID;

/** A login account. {@code passwordHash} is an Argon2id hash; the password itself is never kept. */
public record User(UUID id, String email, String passwordHash, String role) {}
