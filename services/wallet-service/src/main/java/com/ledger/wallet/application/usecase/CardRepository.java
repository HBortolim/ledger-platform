package com.ledger.wallet.application.usecase;

import com.ledger.wallet.domain.model.Card;
import java.util.Optional;
import java.util.UUID;

public interface CardRepository {

    Optional<Card> findByOwner(UUID ownerId);

    Optional<Card> findById(UUID cardId);

    /** Returns false, and stores nothing, when the owner already has a card. */
    boolean insertIfAbsent(Card card);
}
