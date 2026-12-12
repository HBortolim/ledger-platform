package com.ledger.wallet.application.usecase;

import com.ledger.wallet.application.projection.ProjectionGateway;
import com.ledger.wallet.application.projection.RebuildResult;
import com.ledger.wallet.domain.model.AuditAction;
import com.ledger.wallet.domain.model.AuthenticatedUser;
import java.util.Optional;
import java.util.UUID;
import org.slf4j.Logger;
import org.slf4j.LoggerFactory;
import org.springframework.stereotype.Service;
import org.springframework.transaction.annotation.Transactional;

@Service
public class RebuildProjectionUseCase {

    private static final Logger logger = LoggerFactory.getLogger(RebuildProjectionUseCase.class);

    private final ProjectionGateway projectionGateway;
    private final WalletRepository walletRepository;
    private final WalletAuditRepository walletAuditRepository;

    public RebuildProjectionUseCase(
            ProjectionGateway projectionGateway,
            WalletRepository walletRepository,
            WalletAuditRepository walletAuditRepository) {
        this.projectionGateway = projectionGateway;
        this.walletRepository = walletRepository;
        this.walletAuditRepository = walletAuditRepository;
    }

    @Transactional
    public Optional<RebuildResult> execute(UUID walletId, AuthenticatedUser principal) {

        var wallet = walletRepository.getById(walletId);
        if (wallet.isEmpty()) {
            return Optional.empty();
        }

        RebuildResult response = projectionGateway.rebuild(walletId);

        walletAuditRepository.recordAction(walletId, principal.userId(), AuditAction.PROJECTION_REBUILD);

        logger.warn("Projection rebuilt for wallet {} by {}", walletId, principal.userId());

        return Optional.of(response);
    }
}
