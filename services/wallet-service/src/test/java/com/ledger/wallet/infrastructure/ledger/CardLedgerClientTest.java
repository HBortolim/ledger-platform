package com.ledger.wallet.infrastructure.ledger;

import static com.github.tomakehurst.wiremock.client.WireMock.*;
import static org.assertj.core.api.Assertions.assertThat;
import static org.assertj.core.api.Assertions.assertThatThrownBy;

import com.github.tomakehurst.wiremock.WireMockServer;
import com.ledger.wallet.application.ledger.AccountView;
import com.ledger.wallet.application.ledger.HoldView;
import com.ledger.wallet.application.ledger.LedgerReply;
import com.ledger.wallet.domain.exception.LedgerUnavailableException;
import java.math.BigDecimal;
import java.time.Duration;
import java.util.UUID;
import org.junit.jupiter.api.AfterEach;
import org.junit.jupiter.api.BeforeEach;
import org.junit.jupiter.api.Test;

class CardLedgerClientTest {

    private WireMockServer wireMock;
    private CardLedgerClient client;
    private final UUID card = UUID.randomUUID();
    private final UUID merchant = UUID.randomUUID();
    private final UUID hold = UUID.randomUUID();

    @BeforeEach
    void setUp() {
        wireMock = new WireMockServer(0);
        wireMock.start();
        client = new CardLedgerClient(
                LedgerClientConfig.buildRestClient(wireMock.baseUrl(), Duration.ofSeconds(2), Duration.ofSeconds(5)));
    }

    @AfterEach
    void tearDown() {
        wireMock.stop();
    }

    private static com.github.tomakehurst.wiremock.client.MappingBuilder json(
            com.github.tomakehurst.wiremock.client.MappingBuilder m, int status, String body) {
        m.willReturn(aResponse()
                .withStatus(status)
                .withHeader("Content-Type", "application/json")
                .withBody(body));
        return m;
    }

    @Test
    void ensureAccount_sendsTheCardLimitAsAString_and_acceptsCreatedAndReplay() {
        for (int status : new int[] {201, 200}) {
            wireMock.resetAll();
            wireMock.stubFor(json(post(urlEqualTo("/ledger/accounts")), status, "{}"));

            client.ensureAccount(card, "CARD", new BigDecimal("5000.00"));

            wireMock.verify(postRequestedFor(urlEqualTo("/ledger/accounts"))
                    .withRequestBody(equalToJson(
                            "{\"accountId\":\"%s\",\"type\":\"CARD\",\"creditLimit\":\"5000.00\"}".formatted(card))));
        }
    }

    @Test
    void ensureAccount_forAMerchant_omitsTheLimit() {
        wireMock.stubFor(json(post(urlEqualTo("/ledger/accounts")), 201, "{}"));

        client.ensureAccount(merchant, "MERCHANT", null);

        wireMock.verify(postRequestedFor(urlEqualTo("/ledger/accounts"))
                .withRequestBody(equalToJson("{\"accountId\":\"%s\",\"type\":\"MERCHANT\"}".formatted(merchant))));
    }

    @Test
    void ensureAccount_onAnUnexpectedStatus_isUnavailable() {
        wireMock.stubFor(json(post(urlEqualTo("/ledger/accounts")), 500, "{}"));

        assertThatThrownBy(() -> client.ensureAccount(card, "CARD", new BigDecimal("5000.00")))
                .isInstanceOf(LedgerUnavailableException.class);
    }

    @Test
    void account_readsTheBalancesAsDecimals() {
        wireMock.stubFor(json(get(urlEqualTo("/ledger/accounts/" + card)), 200, """
                {"accountId":"%s","type":"CARD","balance":"-45.00","minimumBalance":"-5000.00","held":"10.00","available":"4945.00"}
                """.formatted(card)));

        AccountView view = client.account(card);

        assertThat(view.balance()).isEqualByComparingTo("-45.00");
        assertThat(view.minimumBalance()).isEqualByComparingTo("-5000.00");
        assertThat(view.held()).isEqualByComparingTo("10.00");
        assertThat(view.available()).isEqualByComparingTo("4945.00");
    }

    @Test
    void account_whenTheLedgerHasNoSuchAccount_isUnavailableSoTheCallerRetriesCreation() {
        wireMock.stubFor(json(get(urlEqualTo("/ledger/accounts/" + card)), 404, "{\"code\":\"ACCOUNT_NOT_FOUND\"}"));

        assertThatThrownBy(() -> client.account(card)).isInstanceOf(LedgerUnavailableException.class);
    }

    @Test
    void authorize_returnsOkOnCreatedAndReplay() {
        for (int status : new int[] {201, 200}) {
            wireMock.resetAll();
            wireMock.stubFor(json(post(urlEqualTo("/ledger/holds")), status, "{}"));

            LedgerReply reply = client.authorize(hold, card, merchant, new BigDecimal("60.00"));

            assertThat(reply).isInstanceOf(LedgerReply.Ok.class);
            wireMock.verify(postRequestedFor(urlEqualTo("/ledger/holds"))
                    .withRequestBody(equalToJson(
                            "{\"holdId\":\"%s\",\"cardAccountId\":\"%s\",\"merchantAccountId\":\"%s\",\"amount\":\"60.00\"}"
                                    .formatted(hold, card, merchant))));
        }
    }

    @Test
    void authorize_passesALedgerRejectionThrough() {
        wireMock.stubFor(
                json(post(urlEqualTo("/ledger/holds")), 422, "{\"code\":\"INSUFFICIENT_CREDIT\",\"message\":\"no\"}"));

        LedgerReply reply = client.authorize(hold, card, merchant, new BigDecimal("60.00"));

        assertThat(reply).isEqualTo(new LedgerReply.Rejected(422, "INSUFFICIENT_CREDIT", "no"));
    }

    @Test
    void capture_usesThePostedAtOfTheLedgersPosting() {
        UUID tx = UUID.randomUUID();
        wireMock.stubFor(json(post(urlEqualTo("/ledger/holds/" + hold + "/capture")), 201, """
                {"transactionId":"%s","type":"CARD_CAPTURE","postedAt":"2026-05-19T14:23:00.123Z","entries":[]}
                """.formatted(tx)));

        LedgerReply reply = client.capture(hold, tx, new BigDecimal("45.00"));

        assertThat(reply)
                .isInstanceOfSatisfying(
                        LedgerReply.Ok.class,
                        ok -> assertThat(ok.at().toString()).isEqualTo("2026-05-19T14:23:00.123Z"));
        wireMock.verify(postRequestedFor(urlEqualTo("/ledger/holds/" + hold + "/capture"))
                .withRequestBody(equalToJson("{\"transactionId\":\"%s\",\"amount\":\"45.00\"}".formatted(tx))));
    }

    @Test
    void capture_conflictIsARejection() {
        wireMock.stubFor(
                json(post(urlEqualTo("/ledger/holds/" + hold + "/capture")), 409, "{\"code\":\"HOLD_CONFLICT\"}"));

        assertThat(client.capture(hold, UUID.randomUUID(), new BigDecimal("1.00")))
                .isInstanceOfSatisfying(LedgerReply.Rejected.class, r -> {
                    assertThat(r.status()).isEqualTo(409);
                    assertThat(r.code()).isEqualTo("HOLD_CONFLICT");
                });
    }

    @Test
    void voidHold_postsToTheVoidRoute() {
        wireMock.stubFor(json(post(urlEqualTo("/ledger/holds/" + hold + "/void")), 200, "{}"));

        assertThat(client.voidHold(hold)).isInstanceOf(LedgerReply.Ok.class);
    }

    @Test
    void refund_sendsTheCaptureItReverses() {
        UUID tx = UUID.randomUUID();
        UUID capture = UUID.randomUUID();
        wireMock.stubFor(json(post(urlEqualTo("/ledger/refunds")), 201, """
                {"transactionId":"%s","type":"CARD_REFUND","postedAt":"2026-05-19T14:23:00Z","entries":[]}
                """.formatted(tx)));

        assertThat(client.refund(tx, capture, new BigDecimal("20.00"))).isInstanceOf(LedgerReply.Ok.class);
        wireMock.verify(postRequestedFor(urlEqualTo("/ledger/refunds"))
                .withRequestBody(
                        equalToJson("{\"transactionId\":\"%s\",\"captureTransactionId\":\"%s\",\"amount\":\"20.00\"}"
                                .formatted(tx, capture))));
    }

    @Test
    void hold_readsTheHoldOrReturnsEmpty() {
        wireMock.stubFor(json(get(urlEqualTo("/ledger/holds/" + hold)), 200, """
                {"holdId":"%s","cardAccountId":"%s","merchantAccountId":"%s","amount":"60.00","capturedAmount":"0.00",
                 "status":"ACTIVE","expiresAt":"2026-05-26T14:23:00Z"}
                """.formatted(hold, card, merchant)));
        UUID missing = UUID.randomUUID();
        wireMock.stubFor(json(get(urlEqualTo("/ledger/holds/" + missing)), 404, "{\"code\":\"HOLD_NOT_FOUND\"}"));

        HoldView view = client.hold(hold).orElseThrow();

        assertThat(view.status()).isEqualTo("ACTIVE");
        assertThat(view.amount()).isEqualByComparingTo("60.00");
        assertThat(view.capturedAmount()).isEqualByComparingTo("0.00");
        assertThat(view.expiresAt().toString()).isEqualTo("2026-05-26T14:23:00Z");
        assertThat(client.hold(missing)).isEmpty();
    }

    @Test
    void anUnreachableLedger_isUnavailable() {
        wireMock.stop();

        assertThatThrownBy(() -> client.voidHold(hold)).isInstanceOf(LedgerUnavailableException.class);
    }
}
