package com.ledger.wallet.application.usecase;

import com.ledger.wallet.application.command.AuthorizeCommand;
import com.ledger.wallet.application.idempotency.IdempotentExecutor;
import com.ledger.wallet.application.idempotency.RequestFingerprint;
import com.ledger.wallet.application.ledger.CardLedger;
import com.ledger.wallet.application.ledger.LedgerGateway;
import com.ledger.wallet.application.ledger.LedgerReply;
import com.ledger.wallet.domain.exception.DomainValidationException;
import com.ledger.wallet.domain.exception.code.DomainErrorCode;
import com.ledger.wallet.domain.model.AuthenticatedUser;
import com.ledger.wallet.domain.model.DomainError;
import java.math.BigDecimal;
import java.time.Instant;
import java.util.LinkedHashMap;
import java.util.List;
import java.util.Map;
import java.util.Optional;
import java.util.UUID;
import java.util.function.Function;
import org.springframework.stereotype.Service;
import tools.jackson.core.JacksonException;
import tools.jackson.databind.ObjectMapper;

/**
 * The merchant side of a card payment: authorize, capture, void and refund. Admin-only for now, as a
 * stand-in for the merchant; a checkout will call the same methods with a catalog price.
 *
 * <p>Every call needs an Idempotency-Key. The key gives the ledger id of the call (ADR-0006): the
 * authorization id for an authorize, the transaction id for a capture or a refund.
 */
@Service
public class CardPaymentUseCase {

    private static final ObjectMapper MAPPER = new ObjectMapper();

    private final CardRepository cards;
    private final MerchantRepository merchants;
    private final MerchantAccountsInitializer merchantAccounts;
    private final CardLedger cardLedger;
    private final LedgerGateway ledgerGateway;
    private final IdempotentExecutor executor;

    public CardPaymentUseCase(
            CardRepository cards,
            MerchantRepository merchants,
            MerchantAccountsInitializer merchantAccounts,
            CardLedger cardLedger,
            LedgerGateway ledgerGateway,
            IdempotentExecutor executor) {
        this.cards = cards;
        this.merchants = merchants;
        this.merchantAccounts = merchantAccounts;
        this.cardLedger = cardLedger;
        this.ledgerGateway = ledgerGateway;
        this.executor = executor;
    }

    public TransferOutcome authorize(AuthorizeCommand command, String key, AuthenticatedUser admin) {
        requireCard(command.cardId());
        requireMerchant(command.merchantId());

        String fingerprint = RequestFingerprint.ofCardOperation(
                "AUTHORIZE", null, command.cardId(), command.merchantId(), command.amount());
        return executor.execute(
                admin.userId(),
                key,
                fingerprint,
                holdId -> {
                    merchantAccounts.ensureAll();
                    return outcome(
                            cardLedger.authorize(holdId, command.cardId(), command.merchantId(), command.amount()),
                            201,
                            at -> authorized(holdId, at));
                },
                holdId -> cardLedger
                        .hold(holdId)
                        .map(hold -> new TransferOutcome(201, authorized(holdId, Instant.now()))));
    }

    public TransferOutcome capture(UUID authorizationId, BigDecimal amount, String key, AuthenticatedUser admin) {
        String fingerprint = RequestFingerprint.ofCardOperation("CAPTURE", authorizationId, null, null, amount);
        return executor.execute(
                admin.userId(),
                key,
                fingerprint,
                transactionId -> outcome(
                        cardLedger.capture(authorizationId, transactionId, amount),
                        201,
                        at -> posted(transactionId, "CAPTURED", at)),
                transactionId -> recoverPosting(transactionId, "CAPTURED"));
    }

    public TransferOutcome voidAuthorization(UUID authorizationId, String key, AuthenticatedUser admin) {
        String fingerprint = RequestFingerprint.ofCardOperation("VOID", authorizationId, null, null, null);
        return executor.execute(
                admin.userId(),
                key,
                fingerprint,
                ignored -> outcome(cardLedger.voidHold(authorizationId), 200, at -> voided(authorizationId)),
                ignored -> cardLedger
                        .hold(authorizationId)
                        .filter(hold -> "VOIDED".equals(hold.status()))
                        .map(hold -> new TransferOutcome(200, voided(authorizationId))));
    }

    public TransferOutcome refund(UUID captureTransactionId, BigDecimal amount, String key, AuthenticatedUser admin) {
        String fingerprint = RequestFingerprint.ofCardOperation("REFUND", captureTransactionId, null, null, amount);
        return executor.execute(
                admin.userId(),
                key,
                fingerprint,
                transactionId -> outcome(
                        cardLedger.refund(transactionId, captureTransactionId, amount),
                        201,
                        at -> posted(transactionId, "REFUNDED", at)),
                transactionId -> recoverPosting(transactionId, "REFUNDED"));
    }

    // The request names a card or merchant that is not ours: refuse before the ledger is asked.
    private void requireCard(UUID cardId) {
        if (cards.findById(cardId).isEmpty()) {
            throw new DomainValidationException(
                    List.of(DomainError.of(DomainErrorCode.CARD_NOT_FOUND, "card does not exist")));
        }
    }

    private void requireMerchant(UUID merchantId) {
        if (merchants.findAll().stream().noneMatch(m -> m.id().equals(merchantId))) {
            throw new DomainValidationException(
                    List.of(DomainError.of(DomainErrorCode.MERCHANT_NOT_FOUND, "merchant does not exist")));
        }
    }

    /** The ledger's refusal keeps its status and code; a success is turned into the body {@code onOk} builds. */
    private TransferOutcome outcome(LedgerReply reply, int okStatus, Function<Instant, String> onOk) {
        return switch (reply) {
            case LedgerReply.Ok(Instant at) -> new TransferOutcome(okStatus, onOk.apply(at));
            case LedgerReply.Rejected(int status, String code, String message) ->
                new TransferOutcome(status, RejectionBody.json(code, message));
        };
    }

    private Optional<TransferOutcome> recoverPosting(UUID transactionId, String status) {
        return ledgerGateway
                .getTransaction(transactionId)
                .map(posting -> new TransferOutcome(201, posted(transactionId, status, posting.postedAt())));
    }

    private String authorized(UUID authorizationId, Instant at) {
        Map<String, Object> body = new LinkedHashMap<>();
        body.put("authorizationId", authorizationId.toString());
        body.put("status", "AUTHORIZED");
        body.put("at", at.toString());
        return json(body);
    }

    private String posted(UUID transactionId, String status, Instant at) {
        Map<String, Object> body = new LinkedHashMap<>();
        body.put("transactionId", transactionId.toString());
        body.put("status", status);
        body.put("at", at.toString());
        return json(body);
    }

    private String voided(UUID authorizationId) {
        Map<String, Object> body = new LinkedHashMap<>();
        body.put("authorizationId", authorizationId.toString());
        body.put("status", "VOIDED");
        return json(body);
    }

    private String json(Object value) {
        try {
            return MAPPER.writeValueAsString(value);
        } catch (JacksonException e) {
            throw new IllegalStateException("Failed to serialize card payment response", e);
        }
    }
}
