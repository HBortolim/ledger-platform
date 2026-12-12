package com.ledger.wallet.api.dto;

import com.ledger.wallet.application.usecase.WalletView;
import java.time.Instant;
import java.util.UUID;

public record CreateWalletResponse(UUID walletId, String currency, String status, Instant createdAt) {

    public static CreateWalletResponse from(WalletView view) {
        return new CreateWalletResponse(view.walletId(), view.currency(), view.status(), view.createdAt());
    }
}
