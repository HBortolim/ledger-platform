package com.ledger.wallet.application.ledger;

import java.util.List;
import java.util.Optional;
import java.util.UUID;

/**
 * What the wallet needs from the ledger. Implemented over HTTP in {@code infrastructure.ledger};
 * an unreachable ledger surfaces as {@code LedgerUnavailableException}.
 */
public interface LedgerGateway {

    PostPostingResult postPosting(
            UUID transactionId, String type, String description, List<LedgerEntryInstruction> entries);

    Optional<LedgerPosting> getTransaction(UUID transactionId);
}
