package com.ledger.wallet.application.usecase;

import com.ledger.wallet.application.ledger.AccountView;
import com.ledger.wallet.application.ledger.CardLedger;
import com.ledger.wallet.domain.exception.WalletAccessDeniedException;
import com.ledger.wallet.domain.model.AuthenticatedUser;
import com.ledger.wallet.domain.model.Card;
import java.math.BigDecimal;
import java.util.UUID;
import org.springframework.stereotype.Service;

@Service
public class GetCardUseCase {

    private final CardRepository cards;
    private final CardLedger ledger;

    public GetCardUseCase(CardRepository cards, CardLedger ledger) {
        this.cards = cards;
        this.ledger = ledger;
    }

    /** A card that does not exist and someone else's look the same: both are forbidden. */
    public CardView execute(UUID cardId, AuthenticatedUser principal) {
        Card card = cards.findById(cardId)
                .filter(c -> c.ownerId().equals(principal.userId()))
                .orElseThrow(WalletAccessDeniedException::new);

        AccountView account = ledger.account(cardId);
        BigDecimal owed = account.balance().negate().max(BigDecimal.ZERO);
        return new CardView(card.id(), "USD", card.creditLimit(), owed, account.held(), account.available());
    }
}
