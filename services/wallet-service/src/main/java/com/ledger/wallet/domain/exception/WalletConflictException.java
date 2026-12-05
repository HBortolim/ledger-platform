package com.ledger.wallet.domain.exception;

/** Maps to 409; DomainValidationException is hard-wired to 422. */
public class WalletConflictException extends RuntimeException {

    private final String code;

    public WalletConflictException(String code, String message) {
        super(message);
        this.code = code;
    }

    public String getCode() {
        return code;
    }
}
