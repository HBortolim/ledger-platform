package com.ledger.wallet.infrastructure.ledger;

import com.ledger.wallet.application.ledger.AccountView;
import com.ledger.wallet.application.ledger.CardLedger;
import com.ledger.wallet.application.ledger.HoldView;
import com.ledger.wallet.application.ledger.LedgerPosting;
import com.ledger.wallet.application.ledger.LedgerReply;
import com.ledger.wallet.domain.exception.LedgerUnavailableException;
import com.ledger.wallet.infrastructure.ledger.dto.LedgerAccountResponse;
import com.ledger.wallet.infrastructure.ledger.dto.LedgerErrorResponse;
import com.ledger.wallet.infrastructure.ledger.dto.LedgerHoldResponse;
import java.math.BigDecimal;
import java.time.Instant;
import java.util.LinkedHashMap;
import java.util.Map;
import java.util.Optional;
import java.util.Set;
import java.util.UUID;
import java.util.function.Supplier;
import org.springframework.stereotype.Component;
import org.springframework.web.client.ResourceAccessException;
import org.springframework.web.client.RestClient;

/** No retries here, as in {@link LedgerClient}: every operation is idempotent, so the caller can retry. */
@Component
public class CardLedgerClient implements CardLedger {

    /** Answers that mean "the ledger understood and said no", not "the ledger is broken". */
    private static final Set<Integer> REJECTIONS = Set.of(400, 404, 409, 422);

    private final RestClient restClient;

    public CardLedgerClient(RestClient ledgerRestClient) {
        this.restClient = ledgerRestClient;
    }

    @Override
    public void ensureAccount(UUID accountId, String type, BigDecimal creditLimit) {
        Map<String, Object> body = new LinkedHashMap<>();
        body.put("accountId", accountId);
        body.put("type", type);
        if (creditLimit != null) {
            body.put("creditLimit", amount(creditLimit));
        }
        call(() -> restClient.post().uri("/ledger/accounts").body(body).exchange((request, response) -> {
            int status = response.getStatusCode().value();
            if (status == 201 || status == 200) {
                return null;
            }
            throw unexpected(status);
        }));
    }

    @Override
    public AccountView account(UUID accountId) {
        LedgerAccountResponse account = call(() -> restClient
                .get()
                .uri("/ledger/accounts/{id}", accountId)
                .exchange((request, response) -> {
                    int status = response.getStatusCode().value();
                    if (status == 200) {
                        return response.bodyTo(LedgerAccountResponse.class);
                    }
                    // 404 included: the row exists here but the ledger account was never created.
                    throw unexpected(status);
                }));
        return new AccountView(
                account.accountId(),
                account.type(),
                decimal(account.balance()),
                decimal(account.minimumBalance()),
                decimal(account.held()),
                decimal(account.available()));
    }

    @Override
    public LedgerReply authorize(UUID holdId, UUID cardId, UUID merchantId, BigDecimal amount) {
        Map<String, Object> body = Map.of(
                "holdId", holdId, "cardAccountId", cardId, "merchantAccountId", merchantId, "amount", amount(amount));
        return reply(restClient.post().uri("/ledger/holds").body(body), false);
    }

    @Override
    public LedgerReply capture(UUID holdId, UUID transactionId, BigDecimal amount) {
        Map<String, Object> body = Map.of("transactionId", transactionId, "amount", amount(amount));
        return reply(restClient.post().uri("/ledger/holds/{id}/capture", holdId).body(body), true);
    }

    @Override
    public LedgerReply voidHold(UUID holdId) {
        return reply(restClient.post().uri("/ledger/holds/{id}/void", holdId), false);
    }

    @Override
    public LedgerReply refund(UUID transactionId, UUID captureTransactionId, BigDecimal amount) {
        Map<String, Object> body = Map.of(
                "transactionId", transactionId,
                "captureTransactionId", captureTransactionId,
                "amount", amount(amount));
        return reply(restClient.post().uri("/ledger/refunds").body(body), true);
    }

    @Override
    public Optional<HoldView> hold(UUID holdId) {
        return call(() -> restClient.get().uri("/ledger/holds/{id}", holdId).exchange((request, response) -> {
            int status = response.getStatusCode().value();
            if (status == 200) {
                LedgerHoldResponse hold = response.bodyTo(LedgerHoldResponse.class);
                return Optional.of(new HoldView(
                        hold.holdId(),
                        hold.cardAccountId(),
                        hold.merchantAccountId(),
                        decimal(hold.amount()),
                        decimal(hold.capturedAmount()),
                        hold.status(),
                        hold.expiresAt()));
            }
            if (status == 404) {
                return Optional.<HoldView>empty();
            }
            throw unexpected(status);
        }));
    }

    /** {@code posting}: the success body is a ledger posting whose time is reported; otherwise the time is now. */
    private LedgerReply reply(RestClient.RequestBodySpec request, boolean posting) {
        return call(() -> request.exchange((req, response) -> {
            int status = response.getStatusCode().value();
            if (status == 201 || status == 200) {
                Instant at = posting ? response.bodyTo(LedgerPosting.class).postedAt() : Instant.now();
                return new LedgerReply.Ok(at);
            }
            if (REJECTIONS.contains(status)) {
                LedgerErrorResponse error = response.bodyTo(LedgerErrorResponse.class);
                return new LedgerReply.Rejected(status, error.code(), error.message());
            }
            throw unexpected(status);
        }));
    }

    private static <T> T call(Supplier<T> exchange) {
        try {
            return exchange.get();
        } catch (ResourceAccessException ex) {
            throw new LedgerUnavailableException("ledger service unreachable", ex);
        }
    }

    private static LedgerUnavailableException unexpected(int status) {
        return new LedgerUnavailableException("ledger service responded with unexpected status " + status);
    }

    private static String amount(BigDecimal value) {
        return value.setScale(2, java.math.RoundingMode.UNNECESSARY).toPlainString();
    }

    private static BigDecimal decimal(String value) {
        return value == null ? null : new BigDecimal(value);
    }
}
