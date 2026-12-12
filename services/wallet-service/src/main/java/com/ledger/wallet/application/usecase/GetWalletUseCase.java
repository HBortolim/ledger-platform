package com.ledger.wallet.application.usecase;

import com.ledger.wallet.domain.model.AuthenticatedUser;
import java.util.Optional;
import java.util.UUID;
import org.slf4j.Logger;
import org.slf4j.LoggerFactory;
import org.springframework.stereotype.Service;
import org.springframework.transaction.annotation.Transactional;

@Service
public class GetWalletUseCase {

    private static final Logger logger = LoggerFactory.getLogger(GetWalletUseCase.class);

    private final WalletRepository repository;

    public GetWalletUseCase(WalletRepository walletRepository) {
        this.repository = walletRepository;
    }

    @Transactional(readOnly = true)
    public Optional<WalletView> execute(UUID walletId, AuthenticatedUser principal) {

        final var walletOpt = repository.getById(walletId, principal.userId());
        if (walletOpt.isEmpty()) return Optional.empty();

        return Optional.of(WalletView.of(walletOpt.get()));
    }
}
