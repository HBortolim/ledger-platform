package com.ledger.wallet.application.ledger;

import java.math.BigDecimal;
import java.util.UUID;

public record LedgerEntryInstruction(UUID accountId, LedgerEntryType entryType, BigDecimal amount) {}
