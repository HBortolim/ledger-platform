package com.ledger.wallet.application.command;

import java.math.BigDecimal;
import java.util.UUID;

public record AuthorizeCommand(UUID cardId, UUID merchantId, BigDecimal amount) {}
