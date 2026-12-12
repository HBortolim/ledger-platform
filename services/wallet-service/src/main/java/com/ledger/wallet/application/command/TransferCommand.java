package com.ledger.wallet.application.command;

import java.math.BigDecimal;
import java.util.UUID;

/** A request to move money between two wallets, as the use case sees it (no HTTP, no validation annotations). */
public record TransferCommand(UUID sourceWalletId, UUID destinationWalletId, BigDecimal amount, String description) {}
