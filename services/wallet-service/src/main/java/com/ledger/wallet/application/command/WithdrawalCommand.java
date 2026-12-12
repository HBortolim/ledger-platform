package com.ledger.wallet.application.command;

import java.math.BigDecimal;
import java.util.UUID;

public record WithdrawalCommand(UUID sourceWalletId, BigDecimal amount, String description) {}
