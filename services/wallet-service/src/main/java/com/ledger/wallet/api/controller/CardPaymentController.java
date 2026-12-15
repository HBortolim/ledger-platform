package com.ledger.wallet.api.controller;

import com.ledger.wallet.api.dto.AmountRequest;
import com.ledger.wallet.api.dto.AuthorizeRequest;
import com.ledger.wallet.application.usecase.CardPaymentUseCase;
import com.ledger.wallet.application.usecase.TransferOutcome;
import com.ledger.wallet.domain.model.AuthenticatedUser;
import jakarta.validation.Valid;
import java.util.UUID;
import org.springframework.http.MediaType;
import org.springframework.http.ResponseEntity;
import org.springframework.security.core.annotation.AuthenticationPrincipal;
import org.springframework.web.bind.annotation.PathVariable;
import org.springframework.web.bind.annotation.PostMapping;
import org.springframework.web.bind.annotation.RequestBody;
import org.springframework.web.bind.annotation.RequestHeader;
import org.springframework.web.bind.annotation.RestController;

/** Stand-in for a merchant. Admin-only, enforced by SecurityConfig on {@code /admin/**}. */
@RestController
public class CardPaymentController {

    private final CardPaymentUseCase cardPaymentUseCase;

    public CardPaymentController(CardPaymentUseCase cardPaymentUseCase) {
        this.cardPaymentUseCase = cardPaymentUseCase;
    }

    @PostMapping("/admin/card-authorizations")
    public ResponseEntity<String> authorize(
            @RequestHeader("Idempotency-Key") String idempotencyKey,
            @Valid @RequestBody AuthorizeRequest request,
            @AuthenticationPrincipal AuthenticatedUser principal) {
        return reply(cardPaymentUseCase.authorize(request.toCommand(), idempotencyKey, principal));
    }

    @PostMapping("/admin/card-authorizations/{authorizationId}/capture")
    public ResponseEntity<String> capture(
            @PathVariable UUID authorizationId,
            @RequestHeader("Idempotency-Key") String idempotencyKey,
            @Valid @RequestBody AmountRequest request,
            @AuthenticationPrincipal AuthenticatedUser principal) {
        return reply(cardPaymentUseCase.capture(authorizationId, request.amount(), idempotencyKey, principal));
    }

    @PostMapping("/admin/card-authorizations/{authorizationId}/void")
    public ResponseEntity<String> voidAuthorization(
            @PathVariable UUID authorizationId,
            @RequestHeader("Idempotency-Key") String idempotencyKey,
            @AuthenticationPrincipal AuthenticatedUser principal) {
        return reply(cardPaymentUseCase.voidAuthorization(authorizationId, idempotencyKey, principal));
    }

    @PostMapping("/admin/card-captures/{transactionId}/refunds")
    public ResponseEntity<String> refund(
            @PathVariable UUID transactionId,
            @RequestHeader("Idempotency-Key") String idempotencyKey,
            @Valid @RequestBody AmountRequest request,
            @AuthenticationPrincipal AuthenticatedUser principal) {
        return reply(cardPaymentUseCase.refund(transactionId, request.amount(), idempotencyKey, principal));
    }

    private static ResponseEntity<String> reply(TransferOutcome outcome) {
        return ResponseEntity.status(outcome.httpStatus())
                .contentType(MediaType.APPLICATION_JSON)
                .body(outcome.body());
    }
}
