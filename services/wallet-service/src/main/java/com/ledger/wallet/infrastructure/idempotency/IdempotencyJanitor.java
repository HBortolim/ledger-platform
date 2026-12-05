package com.ledger.wallet.infrastructure.idempotency;

import com.ledger.wallet.application.idempotency.IdempotencyRepository;
import java.time.Duration;
import java.time.Instant;
import org.springframework.scheduling.annotation.Scheduled;
import org.springframework.stereotype.Component;

@Component
public class IdempotencyJanitor {

    private static final Duration PENDING_TIMEOUT = Duration.ofSeconds(60);

    private final IdempotencyRepository repository;

    public IdempotencyJanitor(IdempotencyRepository repository) {
        this.repository = repository;
    }

    // "000" turns seconds into milliseconds without a SpEL bean lookup, which cannot find
    // @ConfigurationProperties beans by their simple name.
    @Scheduled(fixedDelayString = "${ledger.idempotency.pending-sweep-seconds}000")
    public void sweep() {
        Instant now = Instant.now();
        repository.failStalePending(now.minus(PENDING_TIMEOUT));
        repository.deleteExpired(now);
    }
}
