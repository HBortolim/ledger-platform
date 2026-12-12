package com.ledger.wallet.application.ledger;

import java.util.UUID;

public record LedgerPostingEntry(UUID entryId, UUID accountId, String entryType, String amount) {}
