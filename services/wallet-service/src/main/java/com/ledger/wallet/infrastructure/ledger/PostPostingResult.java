package com.ledger.wallet.infrastructure.ledger;

import com.ledger.wallet.infrastructure.ledger.dto.LedgerPosting;
import com.ledger.wallet.infrastructure.ledger.dto.LedgerPostingEntry;
import java.time.Instant;
import java.util.List;

public sealed interface PostPostingResult {

    record Posted(Instant postedAt, List<LedgerPostingEntry> entries) implements PostPostingResult {}

    /** The §9.2 recovery signal, not an error: treat as success with the original's data. */
    record AlreadyPosted(LedgerPosting original) implements PostPostingResult {}

    record Rejected(String code, String message) implements PostPostingResult {}
}
