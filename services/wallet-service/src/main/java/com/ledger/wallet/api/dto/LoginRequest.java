package com.ledger.wallet.api.dto;

import jakarta.validation.constraints.NotBlank;

public record LoginRequest(@NotBlank String email, @NotBlank String password) {

    // The generated toString would print the password into any log line that formats the request.
    @Override
    public String toString() {
        return "LoginRequest[email=***, password=***]";
    }
}
