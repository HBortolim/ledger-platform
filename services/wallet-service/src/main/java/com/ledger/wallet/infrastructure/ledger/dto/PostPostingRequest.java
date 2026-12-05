package com.ledger.wallet.infrastructure.ledger.dto;

import java.util.List;
import java.util.UUID;

public record PostPostingRequest(
        UUID transactionId, String type, String description, List<PostPostingEntryRequest> entries) {}
