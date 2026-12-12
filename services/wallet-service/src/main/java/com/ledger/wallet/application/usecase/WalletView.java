package com.ledger.wallet.application.usecase;

import com.ledger.wallet.domain.model.Wallet;
import java.time.Instant;
import java.util.UUID;

/** What a wallet use case returns; the controller turns it into the HTTP body. */
public record WalletView(UUID walletId, String currency, String status, Instant createdAt) {

    public static WalletView of(Wallet wallet) {
        return new WalletView(wallet.id(), wallet.currency(), wallet.status().name(), wallet.createdAt());
    }
}
