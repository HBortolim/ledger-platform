package com.ledger.wallet.api.dto;

import com.ledger.wallet.application.usecase.WalletView;
import java.time.Instant;
import java.util.UUID;

public record GetWalletResponse(UUID walletId, String currency, String status, Instant createdAt) {

    public static GetWalletResponse from(WalletView view) {
        return new GetWalletResponse(view.walletId(), view.currency(), view.status(), view.createdAt());
    }
}
