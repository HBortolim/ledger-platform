package com.ledger.wallet.application.usecase;

import java.util.List;
import tools.jackson.databind.ObjectMapper;

/**
 * The stored 422 body for a posting the ledger rejected. It is replayed verbatim for the same
 * Idempotency-Key, so its shape is the API's error shape: {"errors":[{"code","message"}]}.
 */
final class RejectionBody {

    private record Error(String code, String message) {}

    private record Body(List<Error> errors) {}

    private static final ObjectMapper MAPPER = new ObjectMapper();

    private RejectionBody() {}

    static String json(String code, String message) {
        return MAPPER.writeValueAsString(new Body(List.of(new Error(code, message))));
    }
}
