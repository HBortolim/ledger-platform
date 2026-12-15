package com.ledger.wallet.application.usecase;

import static org.assertj.core.api.Assertions.assertThatThrownBy;
import static org.mockito.ArgumentMatchers.any;
import static org.mockito.ArgumentMatchers.eq;
import static org.mockito.Mockito.doNothing;
import static org.mockito.Mockito.doThrow;
import static org.mockito.Mockito.mock;
import static org.mockito.Mockito.times;
import static org.mockito.Mockito.verify;
import static org.mockito.Mockito.when;

import com.ledger.wallet.application.ledger.CardLedger;
import com.ledger.wallet.domain.exception.LedgerUnavailableException;
import com.ledger.wallet.domain.model.Merchant;
import java.util.List;
import java.util.UUID;
import org.junit.jupiter.api.Test;

class MerchantAccountsInitializerTest {

    private final CardLedger ledger = mock(CardLedger.class);
    private final MerchantRepository merchants = mock(MerchantRepository.class);
    private final Merchant first = new Merchant(UUID.randomUUID(), "Volt Electronics", "ELECTRONICS");
    private final Merchant second = new Merchant(UUID.randomUUID(), "Page Turner", "BOOKS");
    private final MerchantAccountsInitializer initializer = new MerchantAccountsInitializer(merchants, ledger);

    @Test
    void ensureAll_createsOneLedgerAccountPerMerchantOnlyOnce() {
        when(merchants.findAll()).thenReturn(List.of(first, second));

        initializer.ensureAll();
        initializer.ensureAll();

        verify(ledger, times(1)).ensureAccount(first.id(), "MERCHANT", null);
        verify(ledger, times(1)).ensureAccount(second.id(), "MERCHANT", null);
    }

    @Test
    void ensureAll_afterTheLedgerWasDown_triesAgainOnTheNextCall() {
        when(merchants.findAll()).thenReturn(List.of(first));
        doThrow(new LedgerUnavailableException("down")).when(ledger).ensureAccount(eq(first.id()), any(), any());

        assertThatThrownBy(initializer::ensureAll).isInstanceOf(LedgerUnavailableException.class);

        doNothing().when(ledger).ensureAccount(eq(first.id()), any(), any());
        initializer.ensureAll();
        initializer.ensureAll();

        verify(ledger, times(2)).ensureAccount(first.id(), "MERCHANT", null);
    }
}
