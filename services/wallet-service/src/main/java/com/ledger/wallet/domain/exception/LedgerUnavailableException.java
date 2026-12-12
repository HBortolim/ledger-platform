package com.ledger.wallet.domain.exception;

/** Surface as 503 + Retry-After, never 500 (NFR-AVAIL-4). */
public class LedgerUnavailableException extends RuntimeException {

    public LedgerUnavailableException(String message) {
        super(message);
    }

    public LedgerUnavailableException(String message, Throwable cause) {
        super(message, cause);
    }
}
