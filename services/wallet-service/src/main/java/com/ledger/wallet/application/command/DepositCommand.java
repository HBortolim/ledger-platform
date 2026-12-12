package com.ledger.wallet.application.command;

import java.math.BigDecimal;
import java.util.UUID;

public record DepositCommand(UUID destinationWalletId, BigDecimal amount, String description) {}
