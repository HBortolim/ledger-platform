package com.ledger.wallet.infrastructure.ledger.dto;

import java.util.UUID;

public record LedgerPostingEntry(UUID entryId, UUID accountId, String entryType, String amount) {}
