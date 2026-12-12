package com.ledger.wallet.application.ledger;

import java.time.Instant;
import java.util.List;
import java.util.UUID;

public record LedgerPosting(
        UUID transactionId, String type, String description, Instant postedAt, List<LedgerPostingEntry> entries) {}
