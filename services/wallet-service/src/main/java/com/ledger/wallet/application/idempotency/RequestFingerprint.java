package com.ledger.wallet.application.idempotency;

import com.ledger.wallet.application.command.DepositCommand;
import com.ledger.wallet.application.command.TransferCommand;
import com.ledger.wallet.application.command.WithdrawalCommand;
import java.math.BigDecimal;
import java.nio.charset.StandardCharsets;
import java.security.MessageDigest;
import java.security.NoSuchAlgorithmException;
import java.util.LinkedHashMap;
import java.util.Map;
import java.util.UUID;
import tools.jackson.databind.ObjectMapper;

/**
 * Hashes a canonical re-serialization, so JSON whitespace or key order cannot defeat replay.
 * {@code description} is excluded: it does not affect the posting, so it must not cause a mismatch.
 */
public final class RequestFingerprint {

    private static final ObjectMapper MAPPER = new ObjectMapper();

    private RequestFingerprint() {}

    public static String of(TransferCommand request) {
        Map<String, Object> canonical = new LinkedHashMap<>();
        canonical.put("sourceWalletId", request.sourceWalletId().toString());
        canonical.put("destinationWalletId", request.destinationWalletId().toString());
        canonical.put("amount", request.amount().toPlainString());

        try {
            String json = MAPPER.writeValueAsString(canonical);
            return sha256Hex(json);
        } catch (Exception e) {
            throw new IllegalStateException("Failed to compute request fingerprint", e);
        }
    }

    public static String of(DepositCommand request) {
        Map<String, Object> canonical = new LinkedHashMap<>();
        canonical.put("amount", request.amount().toPlainString());
        canonical.put("destinationWalletId", request.destinationWalletId().toString());
        canonical.put("type", "DEPOSIT");

        try {
            String json = MAPPER.writeValueAsString(canonical);
            return sha256Hex(json);
        } catch (Exception e) {
            throw new IllegalStateException("Failed to compute request fingerprint", e);
        }
    }

    public static String of(WithdrawalCommand request) {
        Map<String, Object> canonical = new LinkedHashMap<>();
        canonical.put("amount", request.amount().toPlainString());
        canonical.put("sourceWalletId", request.sourceWalletId().toString());
        canonical.put("type", "WITHDRAWAL");

        try {
            String json = MAPPER.writeValueAsString(canonical);
            return sha256Hex(json);
        } catch (Exception e) {
            throw new IllegalStateException("Failed to compute request fingerprint", e);
        }
    }

    /**
     * A card-simulator call. {@code type} and the id from the path are part of the fingerprint, so a key
     * cannot be replayed against another operation or another authorization. Null fields are left out.
     */
    public static String ofCardOperation(String type, UUID targetId, UUID cardId, UUID merchantId, BigDecimal amount) {
        Map<String, Object> canonical = new LinkedHashMap<>();
        canonical.put("type", type);
        if (targetId != null) {
            canonical.put("targetId", targetId.toString());
        }
        if (cardId != null) {
            canonical.put("cardId", cardId.toString());
        }
        if (merchantId != null) {
            canonical.put("merchantId", merchantId.toString());
        }
        if (amount != null) {
            canonical.put("amount", amount.toPlainString());
        }

        try {
            return sha256Hex(MAPPER.writeValueAsString(canonical));
        } catch (Exception e) {
            throw new IllegalStateException("Failed to compute request fingerprint", e);
        }
    }

    private static String sha256Hex(String input) {
        try {
            MessageDigest digest = MessageDigest.getInstance("SHA-256");
            byte[] hash = digest.digest(input.getBytes(StandardCharsets.UTF_8));
            StringBuilder hex = new StringBuilder(hash.length * 2);
            for (byte b : hash) {
                hex.append(String.format("%02x", b));
            }
            return hex.toString();
        } catch (NoSuchAlgorithmException e) {
            throw new IllegalStateException("SHA-256 unavailable", e);
        }
    }
}
