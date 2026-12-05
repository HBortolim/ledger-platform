package com.ledger.wallet.domain.exception;

/** Carries no detail: a missing wallet and someone else's must look the same (AC-5.11). */
public class WalletAccessDeniedException extends RuntimeException {}
