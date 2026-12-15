package com.ledger.wallet.application.usecase;

import com.ledger.wallet.application.ledger.CardLedger;
import com.ledger.wallet.domain.model.Merchant;
import org.springframework.stereotype.Component;

/**
 * Makes sure every merchant has a ledger account, lazily: the service starts without the ledger, and
 * the first authorization pays the cost. A failure leaves it undone, so the next call tries again.
 */
@Component
public class MerchantAccountsInitializer {

    private final MerchantRepository merchants;
    private final CardLedger ledger;
    private volatile boolean done;

    public MerchantAccountsInitializer(MerchantRepository merchants, CardLedger ledger) {
        this.merchants = merchants;
        this.ledger = ledger;
    }

    public void ensureAll() {
        if (done) {
            return;
        }
        for (Merchant merchant : merchants.findAll()) {
            ledger.ensureAccount(merchant.id(), "MERCHANT", null);
        }
        done = true;
    }
}
