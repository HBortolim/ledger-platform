package com.ledger.wallet.application.usecase;

import com.ledger.wallet.domain.model.Merchant;
import java.util.List;
import org.springframework.stereotype.Service;

@Service
public class ListMerchantsUseCase {

    private final MerchantRepository merchants;

    public ListMerchantsUseCase(MerchantRepository merchants) {
        this.merchants = merchants;
    }

    public List<Merchant> execute() {
        return merchants.findAll();
    }
}
