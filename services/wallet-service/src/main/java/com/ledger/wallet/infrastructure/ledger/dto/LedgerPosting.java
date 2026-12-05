package com.ledger.wallet.infrastructure.ledger.dto;

import java.time.Instant;
import java.util.List;
import java.util.UUID;

public record LedgerPosting(
        UUID transactionId, String type, String description, Instant postedAt, List<LedgerPostingEntry> entries) {}
