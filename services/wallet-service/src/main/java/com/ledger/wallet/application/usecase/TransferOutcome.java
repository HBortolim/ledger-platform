package com.ledger.wallet.application.usecase;

public record TransferOutcome(int httpStatus, String body) {}
