package com.ledger.wallet.application.usecase;

import com.ledger.wallet.domain.model.User;
import java.util.Optional;

public interface UserRepository {

    /** {@code email} must already be normalized. */
    Optional<User> findByEmail(String email);

    /** Does nothing when the id or the email already exists, so seeding can run on every start. */
    void insertIfAbsent(User user);
}
