package com.ledger.wallet.api.dto;

import com.ledger.wallet.domain.model.Merchant;
import java.util.UUID;

public record MerchantResponse(UUID merchantId, String name, String category) {

    public static MerchantResponse from(Merchant merchant) {
        return new MerchantResponse(merchant.id(), merchant.name(), merchant.category());
    }
}
