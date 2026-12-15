package com.ledger.wallet.application.idempotency;

import static org.assertj.core.api.Assertions.assertThat;
import static org.assertj.core.api.Assertions.assertThatThrownBy;

import com.ledger.wallet.application.usecase.TransferOutcome;
import com.ledger.wallet.domain.exception.DomainValidationException;
import com.ledger.wallet.domain.exception.LedgerUnavailableException;
import com.ledger.wallet.domain.exception.TransferInProgressException;
import com.ledger.wallet.domain.exception.code.DomainErrorCode;
import com.ledger.wallet.domain.model.IdempotencyRecord;
import com.ledger.wallet.domain.model.IdempotencyStatus;
import java.time.Duration;
import java.time.Instant;
import java.util.Optional;
import java.util.UUID;
import java.util.concurrent.atomic.AtomicInteger;
import org.junit.jupiter.api.Test;

class IdempotentExecutorTest {

    private static final String FINGERPRINT = "f".repeat(64);
    private static final String OTHER_FINGERPRINT = "a".repeat(64);

    private final InMemoryIdempotencyRepository repository = new InMemoryIdempotencyRepository();
    // A short wait, so an unfinished request is reported as in progress quickly.
    private final IdempotentExecutor executor = new IdempotentExecutor(
            new IdempotencyService(repository, Duration.ofHours(24), Duration.ofMillis(100), Duration.ofMillis(20)));
    private final UUID userId = UUID.randomUUID();

    @Test
    void execute_newKey_callsOnceWithTheDerivedIdAndStoresTheOutcome() {
        AtomicInteger calls = new AtomicInteger();

        TransferOutcome outcome = executor.execute(
                userId,
                "k1",
                FINGERPRINT,
                id -> {
                    calls.incrementAndGet();
                    assertThat(id).isEqualTo(IdempotencyKeys.transactionId(userId, "k1"));
                    return new TransferOutcome(201, "{\"ok\":true}");
                },
                id -> Optional.empty());

        assertThat(outcome).isEqualTo(new TransferOutcome(201, "{\"ok\":true}"));
        assertThat(calls).hasValue(1);
        assertThat(repository.find(userId, "k1").orElseThrow().status()).isEqualTo(IdempotencyStatus.COMPLETED);
    }

    @Test
    void execute_sameKeyAndFingerprint_replaysWithoutCallingAgain() {
        AtomicInteger calls = new AtomicInteger();
        java.util.function.Function<UUID, TransferOutcome> call = id -> {
            calls.incrementAndGet();
            return new TransferOutcome(201, "{\"n\":" + calls.get() + "}");
        };
        executor.execute(userId, "k2", FINGERPRINT, call, id -> Optional.empty());

        TransferOutcome replay = executor.execute(userId, "k2", FINGERPRINT, call, id -> Optional.empty());

        assertThat(replay).isEqualTo(new TransferOutcome(201, "{\"n\":1}"));
        assertThat(calls).hasValue(1);
    }

    @Test
    void execute_sameKeyDifferentFingerprint_isAMismatch() {
        executor.execute(userId, "k3", FINGERPRINT, id -> new TransferOutcome(201, "{}"), id -> Optional.empty());

        assertThatThrownBy(() -> executor.execute(
                        userId, "k3", OTHER_FINGERPRINT, id -> new TransferOutcome(201, "{}"), id -> Optional.empty()))
                .isInstanceOf(DomainValidationException.class)
                .satisfies(e -> assertThat(((DomainValidationException) e).getErrors())
                        .extracting(error -> error.code())
                        .containsExactly(DomainErrorCode.IDEMPOTENCY_KEY_MISMATCH));
    }

    @Test
    void execute_unfinishedRequest_isRecoveredFromTheLedgerAndStored() {
        // Another attempt left the key PENDING (it may have crashed after the ledger committed).
        Instant now = Instant.now();
        repository.insertPending(new IdempotencyRecord(
                "k4", userId, FINGERPRINT, IdempotencyStatus.PENDING, null, null, now, now.plusSeconds(3600)));
        UUID expected = IdempotencyKeys.transactionId(userId, "k4");

        TransferOutcome outcome = executor.execute(
                userId,
                "k4",
                FINGERPRINT,
                id -> {
                    throw new AssertionError("must not call again while the first attempt is pending");
                },
                id -> {
                    assertThat(id).isEqualTo(expected);
                    return Optional.of(new TransferOutcome(201, "{\"recovered\":true}"));
                });

        assertThat(outcome).isEqualTo(new TransferOutcome(201, "{\"recovered\":true}"));
        assertThat(repository.find(userId, "k4").orElseThrow().status()).isEqualTo(IdempotencyStatus.COMPLETED);
    }

    @Test
    void execute_unfinishedRequestTheLedgerKnowsNothingAbout_isInProgress() {
        Instant now = Instant.now();
        repository.insertPending(new IdempotencyRecord(
                "k5", userId, FINGERPRINT, IdempotencyStatus.PENDING, null, null, now, now.plusSeconds(3600)));

        assertThatThrownBy(() -> executor.execute(
                        userId, "k5", FINGERPRINT, id -> new TransferOutcome(201, "{}"), id -> Optional.empty()))
                .isInstanceOf(TransferInProgressException.class);
    }

    @Test
    void execute_ledgerUnavailable_marksTheKeyFailedSoARetryCanRun() {
        assertThatThrownBy(() -> executor.execute(
                        userId,
                        "k6",
                        FINGERPRINT,
                        id -> {
                            throw new LedgerUnavailableException("down");
                        },
                        id -> Optional.empty()))
                .isInstanceOf(LedgerUnavailableException.class);

        assertThat(repository.find(userId, "k6").orElseThrow().status()).isEqualTo(IdempotencyStatus.FAILED);

        TransferOutcome retry = executor.execute(
                userId, "k6", FINGERPRINT, id -> new TransferOutcome(201, "{}"), id -> Optional.empty());
        assertThat(retry.httpStatus()).isEqualTo(201);
    }
}
