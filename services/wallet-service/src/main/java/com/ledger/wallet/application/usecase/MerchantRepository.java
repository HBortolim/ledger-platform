package com.ledger.wallet.application.usecase;

import com.ledger.wallet.domain.model.Merchant;
import java.util.List;

public interface MerchantRepository {

    /** In a fixed order (by id). */
    List<Merchant> findAll();
}
