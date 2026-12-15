package com.ledger.wallet.domain.exception.code;

public final class DomainErrorCode {
    public static final String UNSUPPORTED_CURRENCY = "UNSUPPORTED_CURRENCY";

    // FR-5: POST /transfers
    public static final String SELF_TRANSFER = "SELF_TRANSFER";
    public static final String WALLET_NOT_ACTIVE = "WALLET_NOT_ACTIVE";
    public static final String CURRENCY_MISMATCH = "CURRENCY_MISMATCH";
    public static final String INVALID_AMOUNT = "INVALID_AMOUNT";
    public static final String INSUFFICIENT_FUNDS = "INSUFFICIENT_FUNDS";
    public static final String DAILY_LIMIT_EXCEEDED = "DAILY_LIMIT_EXCEEDED";
    public static final String IDEMPOTENCY_KEY_MISMATCH = "IDEMPOTENCY_KEY_MISMATCH";
    public static final String IN_PROGRESS = "IN_PROGRESS";
    public static final String LEDGER_UNAVAILABLE = "LEDGER_UNAVAILABLE";
    public static final String PROJECTION_UNAVAILABLE = "PROJECTION_UNAVAILABLE";

    // FR-3/FR-4: wallet lifecycle
    public static final String WALLET_CLOSED = "WALLET_CLOSED";
    public static final String NONZERO_BALANCE = "NONZERO_BALANCE";

    // POST /auth/login
    public static final String INVALID_CREDENTIALS = "INVALID_CREDENTIALS";

    // Card simulator: the card or merchant named in the request does not exist
    public static final String CARD_NOT_FOUND = "CARD_NOT_FOUND";
    public static final String MERCHANT_NOT_FOUND = "MERCHANT_NOT_FOUND";

    private DomainErrorCode() {}
}
