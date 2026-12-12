package com.ledger.wallet.application.usecase;

import java.util.UUID;

public interface TokenIssuer {

    String issue(UUID userId, String role);

    long lifetimeSeconds();
}
