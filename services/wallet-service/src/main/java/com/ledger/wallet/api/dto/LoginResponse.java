package com.ledger.wallet.api.dto;

public record LoginResponse(String token, long expiresInSeconds) {}
