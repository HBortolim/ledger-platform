package com.ledger.wallet.application.usecase;

import com.ledger.wallet.application.ledger.CardLedger;
import com.ledger.wallet.domain.model.AuthenticatedUser;
import com.ledger.wallet.domain.model.Card;
import java.math.BigDecimal;
import java.time.Instant;
import java.util.UUID;
import org.slf4j.Logger;
import org.slf4j.LoggerFactory;
import org.springframework.beans.factory.annotation.Value;
import org.springframework.stereotype.Service;

/**
 * One card per user. The row is stored first and the ledger account second; both steps can be
 * repeated, so a retry after a ledger outage finishes the job instead of failing.
 * No transaction wraps the two: the row must survive a failed ledger call.
 */
@Service
public class CreateCardUseCase {

    private static final Logger LOGGER = LoggerFactory.getLogger(CreateCardUseCase.class);

    public record Result(Card card, boolean created) {}

    private final CardRepository cards;
    private final CardLedger ledger;
    private final BigDecimal defaultLimit;

    public CreateCardUseCase(
            CardRepository cards, CardLedger ledger, @Value("${cards.default-credit-limit}") BigDecimal defaultLimit) {
        this.cards = cards;
        this.ledger = ledger;
        this.defaultLimit = defaultLimit.setScale(2);
    }

    public Result execute(AuthenticatedUser principal) {
        boolean created = false;
        Card card = cards.findByOwner(principal.userId()).orElse(null);
        if (card == null) {
            Card candidate = new Card(UUID.randomUUID(), principal.userId(), defaultLimit, Instant.now());
            created = cards.insertIfAbsent(candidate);
            // Lost a race with a concurrent request of the same user: use the winner's card.
            card = created ? candidate : cards.findByOwner(principal.userId()).orElseThrow();
        }

        ledger.ensureAccount(card.id(), "CARD", card.creditLimit());

        LOGGER.info("Card {} for user {}", card.id(), principal.userId());
        return new Result(card, created);
    }
}
