package com.ledger.wallet.domain.model;

import java.util.UUID;

/** Who is calling: the user id and role taken from a verified token. */
public record AuthenticatedUser(UUID userId, String role) {}
