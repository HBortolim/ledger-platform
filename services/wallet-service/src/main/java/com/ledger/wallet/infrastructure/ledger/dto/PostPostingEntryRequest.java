package com.ledger.wallet.infrastructure.ledger.dto;

import java.util.UUID;

public record PostPostingEntryRequest(UUID accountId, String entryType, String amount) {}
