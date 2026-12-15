package com.ledger.wallet.api.advice;

import com.ledger.wallet.api.dto.AmountRequest;
import com.ledger.wallet.api.dto.AuthorizeRequest;
import com.ledger.wallet.api.dto.CreateDepositRequest;
import com.ledger.wallet.api.dto.CreateTransferRequest;
import com.ledger.wallet.api.dto.CreateWithdrawalRequest;
import com.ledger.wallet.api.dto.ErrorResponse;
import com.ledger.wallet.api.dto.ValidationErrorResponse;
import com.ledger.wallet.domain.exception.DomainValidationException;
import com.ledger.wallet.domain.exception.InvalidCredentialsException;
import com.ledger.wallet.domain.exception.LedgerUnavailableException;
import com.ledger.wallet.domain.exception.ProjectionUnavailableException;
import com.ledger.wallet.domain.exception.TransferInProgressException;
import com.ledger.wallet.domain.exception.WalletAccessDeniedException;
import com.ledger.wallet.domain.exception.WalletConflictException;
import com.ledger.wallet.domain.exception.code.DomainErrorCode;
import java.util.List;
import org.springframework.http.HttpHeaders;
import org.springframework.http.HttpStatus;
import org.springframework.http.ResponseEntity;
import org.springframework.web.bind.MethodArgumentNotValidException;
import org.springframework.web.bind.annotation.ExceptionHandler;
import org.springframework.web.bind.annotation.RestControllerAdvice;

@RestControllerAdvice
public class GlobalExceptionHandler {

    @ExceptionHandler(DomainValidationException.class)
    public ResponseEntity<ValidationErrorResponse> handleDomainValidation(DomainValidationException ex) {
        List<ErrorResponse> errors = ex.getErrors().stream()
                .map(e -> new ErrorResponse(e.code(), e.message()))
                .toList();
        return ResponseEntity.status(HttpStatus.UNPROCESSABLE_CONTENT).body(new ValidationErrorResponse(errors));
    }

    @ExceptionHandler(LedgerUnavailableException.class)
    public ResponseEntity<ErrorResponse> handleLedgerUnavailable(LedgerUnavailableException ex) {
        return ResponseEntity.status(HttpStatus.SERVICE_UNAVAILABLE)
                .header(HttpHeaders.RETRY_AFTER, "2")
                .body(new ErrorResponse(DomainErrorCode.LEDGER_UNAVAILABLE, null));
    }

    @ExceptionHandler(ProjectionUnavailableException.class)
    public ResponseEntity<ErrorResponse> handleProjectionUnavailable(ProjectionUnavailableException ex) {
        return ResponseEntity.status(HttpStatus.SERVICE_UNAVAILABLE)
                .header(HttpHeaders.RETRY_AFTER, "2")
                .body(new ErrorResponse(DomainErrorCode.PROJECTION_UNAVAILABLE, null));
    }

    @ExceptionHandler(WalletAccessDeniedException.class)
    public ResponseEntity<Void> handleWalletAccessDenied(WalletAccessDeniedException ex) {
        return ResponseEntity.status(HttpStatus.FORBIDDEN).build();
    }

    @ExceptionHandler(InvalidCredentialsException.class)
    public ResponseEntity<ErrorResponse> handleInvalidCredentials(InvalidCredentialsException ex) {
        return ResponseEntity.status(HttpStatus.UNAUTHORIZED)
                .body(new ErrorResponse(DomainErrorCode.INVALID_CREDENTIALS, "invalid email or password"));
    }

    @ExceptionHandler(TransferInProgressException.class)
    public ResponseEntity<ErrorResponse> handleTransferInProgress(TransferInProgressException ex) {
        return ResponseEntity.status(HttpStatus.CONFLICT)
                .body(new ErrorResponse(DomainErrorCode.IN_PROGRESS, "the original request has not completed yet"));
    }

    // Only amount failures become 422 INVALID_AMOUNT (AC-5.6); other validation failures stay 400.
    @ExceptionHandler(MethodArgumentNotValidException.class)
    public ResponseEntity<ValidationErrorResponse> handleValidationError(MethodArgumentNotValidException ex) {
        Object target = ex.getBindingResult().getTarget();
        boolean isTransferAmountFailure = (target instanceof CreateTransferRequest
                        || target instanceof CreateDepositRequest
                        || target instanceof CreateWithdrawalRequest
                        || target instanceof AuthorizeRequest
                        || target instanceof AmountRequest)
                && ex.getBindingResult().getFieldErrors().stream().allMatch(fe -> "amount".equals(fe.getField()));

        if (isTransferAmountFailure) {
            return ResponseEntity.status(HttpStatus.UNPROCESSABLE_CONTENT)
                    .body(new ValidationErrorResponse(List.of(new ErrorResponse(
                            DomainErrorCode.INVALID_AMOUNT,
                            "amount must be greater than 0 with exactly 2 decimal places"))));
        }
        return ResponseEntity.badRequest().build();
    }

    @ExceptionHandler(WalletConflictException.class)
    public ResponseEntity<ErrorResponse> handleWalletConflict(WalletConflictException ex) {
        return ResponseEntity.status(HttpStatus.CONFLICT).body(new ErrorResponse(ex.getCode(), ex.getMessage()));
    }
}
