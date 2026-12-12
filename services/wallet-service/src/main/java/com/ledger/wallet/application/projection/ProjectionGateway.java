package com.ledger.wallet.application.projection;

import java.util.UUID;

/** What the wallet needs from the projection service. An unreachable one surfaces as {@code ProjectionUnavailableException}. */
public interface ProjectionGateway {

    RebuildResult rebuild(UUID walletId);
}
