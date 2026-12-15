package com.ledger.wallet.application.idempotency;

import com.ledger.wallet.application.usecase.TransferOutcome;
import com.ledger.wallet.domain.exception.DomainValidationException;
import com.ledger.wallet.domain.exception.LedgerUnavailableException;
import com.ledger.wallet.domain.exception.TransferInProgressException;
import com.ledger.wallet.domain.exception.code.DomainErrorCode;
import com.ledger.wallet.domain.model.DomainError;
import java.util.List;
import java.util.Optional;
import java.util.UUID;
import java.util.function.Function;
import org.springframework.stereotype.Service;

/**
 * Runs one ledger call at most once per (user, Idempotency-Key). A repeat of a finished call returns
 * the stored outcome; a call that never finished is recovered from the ledger, which is the record
 * of what happened (§9.2).
 */
@Service
public class IdempotentExecutor {

    private final IdempotencyService idempotencyService;

    public IdempotentExecutor(IdempotencyService idempotencyService) {
        this.idempotencyService = idempotencyService;
    }

    /**
     * @param call runs the ledger call for the id derived from the key; an unreachable ledger frees the
     *     key for a retry
     * @param recover asks the ledger whether the call with this id already happened, when another
     *     attempt left the key unfinished
     */
    public TransferOutcome execute(
            UUID userId,
            String key,
            String fingerprint,
            Function<UUID, TransferOutcome> call,
            Function<UUID, Optional<TransferOutcome>> recover) {
        IdempotencyResult result = idempotencyService.begin(userId, key, fingerprint);

        return switch (result) {
            case IdempotencyResult.New(UUID transactionId) -> {
                TransferOutcome outcome;
                try {
                    outcome = call.apply(transactionId);
                } catch (LedgerUnavailableException e) {
                    idempotencyService.markFailed(userId, key);
                    throw e;
                }
                idempotencyService.complete(userId, key, outcome.httpStatus(), outcome.body());
                yield outcome;
            }
            case IdempotencyResult.Replay(int status, String body) -> new TransferOutcome(status, body);
            case IdempotencyResult.Mismatch ignored ->
                throw new DomainValidationException(List.of(DomainError.of(
                        DomainErrorCode.IDEMPOTENCY_KEY_MISMATCH,
                        "Idempotency-Key was already used with a different request")));
            case IdempotencyResult.InProgress ignored -> {
                TransferOutcome recovered = recover.apply(IdempotencyKeys.transactionId(userId, key))
                        .orElseThrow(TransferInProgressException::new);
                idempotencyService.complete(userId, key, recovered.httpStatus(), recovered.body());
                yield recovered;
            }
        };
    }
}
