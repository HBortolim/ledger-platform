package com.ledger.wallet.application.idempotency;

import static org.assertj.core.api.Assertions.assertThat;

import com.ledger.wallet.application.command.DepositCommand;
import com.ledger.wallet.application.command.TransferCommand;
import com.ledger.wallet.application.command.WithdrawalCommand;
import java.math.BigDecimal;
import java.util.UUID;
import org.junit.jupiter.api.Test;
import tools.jackson.databind.ObjectMapper;

class RequestFingerprintTest {

    @Test
    void sameLogicalRequest_producesSameFingerprint() {
        UUID source = UUID.randomUUID();
        UUID destination = UUID.randomUUID();

        TransferCommand a = new TransferCommand(source, destination, new BigDecimal("100.00"), "rent");
        TransferCommand b = new TransferCommand(source, destination, new BigDecimal("100.00"), "rent");

        assertThat(RequestFingerprint.of(a)).isEqualTo(RequestFingerprint.of(b));
    }

    @Test
    void fingerprint_isSha256Hex() {
        TransferCommand request =
                new TransferCommand(UUID.randomUUID(), UUID.randomUUID(), new BigDecimal("1.00"), null);

        String fingerprint = RequestFingerprint.of(request);

        assertThat(fingerprint).hasSize(64).matches("[0-9a-f]{64}");
    }

    @Test
    void differentAmount_producesDifferentFingerprint() {
        UUID source = UUID.randomUUID();
        UUID destination = UUID.randomUUID();

        TransferCommand a = new TransferCommand(source, destination, new BigDecimal("100.00"), null);
        TransferCommand b = new TransferCommand(source, destination, new BigDecimal("999.00"), null);

        assertThat(RequestFingerprint.of(a)).isNotEqualTo(RequestFingerprint.of(b));
    }

    @Test
    void differentWallets_producesDifferentFingerprint() {
        TransferCommand a = new TransferCommand(UUID.randomUUID(), UUID.randomUUID(), new BigDecimal("100.00"), null);
        TransferCommand b = new TransferCommand(UUID.randomUUID(), UUID.randomUUID(), new BigDecimal("100.00"), null);

        assertThat(RequestFingerprint.of(a)).isNotEqualTo(RequestFingerprint.of(b));
    }

    @Test
    void amountScale_100_and_100_00_produceDifferentFingerprints() {
        // Deliberately stricter than numeric equality.
        UUID source = UUID.randomUUID();
        UUID destination = UUID.randomUUID();

        TransferCommand a = new TransferCommand(source, destination, new BigDecimal("100"), null);
        TransferCommand b = new TransferCommand(source, destination, new BigDecimal("100.00"), null);

        assertThat(RequestFingerprint.of(a)).isNotEqualTo(RequestFingerprint.of(b));
    }

    @Test
    void nullDescription_doesNotThrow() {
        TransferCommand request =
                new TransferCommand(UUID.randomUUID(), UUID.randomUUID(), new BigDecimal("5.00"), null);

        assertThat(RequestFingerprint.of(request)).isNotBlank();
    }

    @Test
    void differentDescription_sameWalletsAndAmount_producesSameFingerprint() {
        UUID source = UUID.randomUUID();
        UUID destination = UUID.randomUUID();

        TransferCommand a = new TransferCommand(source, destination, new BigDecimal("100.00"), "rent");
        TransferCommand b = new TransferCommand(source, destination, new BigDecimal("100.00"), "rent (corrected memo)");

        assertThat(RequestFingerprint.of(a)).isEqualTo(RequestFingerprint.of(b));
    }

    @Test
    void fingerprint_stableAcrossFieldOrderAndWhitespaceInSourceJson() throws Exception {
        ObjectMapper mapper = new ObjectMapper();
        UUID source = UUID.randomUUID();
        UUID destination = UUID.randomUUID();

        String compactReordered = String.format(
                "{\"amount\":100.00,\"destinationWalletId\":\"%s\",\"sourceWalletId\":\"%s\"}", destination, source);
        String whitespaced = String.format("""
                {
                  "sourceWalletId" :   "%s"  ,
                  "destinationWalletId":"%s",
                  "amount": 100.00
                }
                """, source, destination);

        TransferCommand a = mapper.readValue(compactReordered, TransferCommand.class);
        TransferCommand b = mapper.readValue(whitespaced, TransferCommand.class);

        assertThat(RequestFingerprint.of(a)).isEqualTo(RequestFingerprint.of(b));
    }

    @Test
    void sameLogicalDepositRequest_producesSameFingerprint() {
        UUID wallet = UUID.randomUUID();

        DepositCommand a = new DepositCommand(wallet, new BigDecimal("100.00"), "rent");
        DepositCommand b = new DepositCommand(wallet, new BigDecimal("100.00"), "rent (corrected)");

        assertThat(RequestFingerprint.of(a)).isEqualTo(RequestFingerprint.of(b));
    }

    @Test
    void sameLogicalWithdrawalRequest_producesSameFingerprint() {
        UUID wallet = UUID.randomUUID();

        WithdrawalCommand a = new WithdrawalCommand(wallet, new BigDecimal("100.00"), "rent");
        WithdrawalCommand b = new WithdrawalCommand(wallet, new BigDecimal("100.00"), "rent (corrected)");

        assertThat(RequestFingerprint.of(a)).isEqualTo(RequestFingerprint.of(b));
    }

    @Test
    void depositAndWithdrawal_sameWalletAndAmount_produceDifferentFingerprints() {
        UUID wallet = UUID.randomUUID();

        DepositCommand deposit = new DepositCommand(wallet, new BigDecimal("100.00"), null);
        WithdrawalCommand withdrawal = new WithdrawalCommand(wallet, new BigDecimal("100.00"), null);

        assertThat(RequestFingerprint.of(deposit)).isNotEqualTo(RequestFingerprint.of(withdrawal));
    }
}
