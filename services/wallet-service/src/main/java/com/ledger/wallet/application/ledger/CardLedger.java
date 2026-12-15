package com.ledger.wallet.application.ledger;

import java.math.BigDecimal;
import java.util.Optional;
import java.util.UUID;

/**
 * The card side of the ledger. Every method may throw {@code LedgerUnavailableException}. The
 * operations are idempotent on the ids passed in, so a retry after an outage is safe.
 */
public interface CardLedger {

    /** Creates the account, or confirms it exists. {@code creditLimit} is null for a merchant. */
    void ensureAccount(UUID accountId, String type, BigDecimal creditLimit);

    AccountView account(UUID accountId);

    LedgerReply authorize(UUID holdId, UUID cardId, UUID merchantId, BigDecimal amount);

    LedgerReply capture(UUID holdId, UUID transactionId, BigDecimal amount);

    LedgerReply voidHold(UUID holdId);

    LedgerReply refund(UUID transactionId, UUID captureTransactionId, BigDecimal amount);

    Optional<HoldView> hold(UUID holdId);
}
