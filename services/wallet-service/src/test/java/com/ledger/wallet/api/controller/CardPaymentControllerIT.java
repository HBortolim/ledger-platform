package com.ledger.wallet.api.controller;

import static com.github.tomakehurst.wiremock.client.WireMock.aResponse;
import static com.github.tomakehurst.wiremock.client.WireMock.equalToJson;
import static com.github.tomakehurst.wiremock.client.WireMock.postRequestedFor;
import static com.github.tomakehurst.wiremock.client.WireMock.urlEqualTo;
import static org.assertj.core.api.Assertions.assertThat;
import static org.springframework.test.web.servlet.request.MockMvcRequestBuilders.post;
import static org.springframework.test.web.servlet.result.MockMvcResultMatchers.header;
import static org.springframework.test.web.servlet.result.MockMvcResultMatchers.jsonPath;
import static org.springframework.test.web.servlet.result.MockMvcResultMatchers.status;

import com.github.tomakehurst.wiremock.WireMockServer;
import com.github.tomakehurst.wiremock.http.Fault;
import com.ledger.wallet.application.idempotency.IdempotencyKeys;
import com.ledger.wallet.application.idempotency.IdempotencyRepository;
import com.ledger.wallet.application.idempotency.RequestFingerprint;
import com.ledger.wallet.application.usecase.MerchantAccountsInitializer;
import com.ledger.wallet.domain.model.IdempotencyRecord;
import com.ledger.wallet.domain.model.IdempotencyStatus;
import com.ledger.wallet.support.BaseIntegrationTest;
import com.ledger.wallet.support.JwtTestHelper;
import java.math.BigDecimal;
import java.time.Instant;
import java.time.temporal.ChronoUnit;
import java.util.UUID;
import org.junit.jupiter.api.BeforeEach;
import org.junit.jupiter.api.Test;
import org.springframework.beans.factory.annotation.Autowired;
import org.springframework.http.MediaType;
import org.springframework.test.context.DynamicPropertyRegistry;
import org.springframework.test.context.DynamicPropertySource;
import org.springframework.test.util.ReflectionTestUtils;
import org.springframework.test.web.servlet.ResultActions;

// WireMock stands in for the Ledger Service. The merchant simulator is admin-only.
class CardPaymentControllerIT extends BaseIntegrationTest {

    private static final WireMockServer LEDGER = new WireMockServer(0);
    private static final String MERCHANT = "20000000-0000-0000-0000-000000000001";
    private static final UUID ADMIN = UUID.randomUUID();

    static {
        LEDGER.start();
    }

    @DynamicPropertySource
    static void ledgerServiceUrl(DynamicPropertyRegistry registry) {
        registry.add("ledger.service.url", LEDGER::baseUrl);
    }

    @Autowired
    private IdempotencyRepository idempotencyRepository;

    @Autowired
    private MerchantAccountsInitializer merchantAccounts;

    private String cardId;

    @BeforeEach
    void setUp() throws Exception {
        LEDGER.resetAll();
        stubLedger("POST", "/ledger/accounts", 201, "{\"accountId\":\"x\",\"type\":\"CARD\"}");
        cardId = objectMapper
                .readTree(mockMvc.perform(post("/cards")
                                .header("Authorization", "Bearer " + JwtTestHelper.tokenFor(UUID.randomUUID())))
                        .andReturn()
                        .getResponse()
                        .getContentAsString())
                .get("cardId")
                .asText();
    }

    private void stubLedger(String method, String url, int status, String body) {
        var builder = "GET".equals(method)
                ? com.github.tomakehurst.wiremock.client.WireMock.get(urlEqualTo(url))
                : com.github.tomakehurst.wiremock.client.WireMock.post(urlEqualTo(url));
        LEDGER.stubFor(builder.willReturn(aResponse()
                .withStatus(status)
                .withHeader("Content-Type", "application/json")
                .withBody(body)));
    }

    private static final String POSTING = """
            {"transactionId":"11111111-1111-1111-1111-111111111111","type":"CAPTURE",
             "postedAt":"2026-12-12T10:00:00.123Z","entries":[]}
            """;

    private ResultActions call(String path, String key, String body, String token) throws Exception {
        var request = post(path).contentType(MediaType.APPLICATION_JSON).content(body);
        if (token != null) {
            request.header("Authorization", "Bearer " + token);
        }
        if (key != null) {
            request.header("Idempotency-Key", key);
        }
        return mockMvc.perform(request);
    }

    private ResultActions asAdmin(String path, String key, String body) throws Exception {
        return call(path, key, body, JwtTestHelper.adminTokenFor(ADMIN));
    }

    private String authorizeBody(String amount) {
        return "{\"cardId\":\"%s\",\"merchantId\":\"%s\",\"amount\":\"%s\"}".formatted(cardId, MERCHANT, amount);
    }

    private static String amountBody(String amount) {
        return "{\"amount\":\"%s\"}".formatted(amount);
    }

    private static String key() {
        return UUID.randomUUID().toString();
    }

    // ---- happy paths ----

    @Test
    void authorize_returns201WithTheDerivedAuthorizationIdAndHoldsOnTheLedger() throws Exception {
        stubLedger("POST", "/ledger/holds", 201, "{}");
        String key = key();

        asAdmin("/admin/card-authorizations", key, authorizeBody("60.00"))
                .andExpect(status().isCreated())
                .andExpect(jsonPath("$.authorizationId")
                        .value(IdempotencyKeys.transactionId(ADMIN, key).toString()))
                .andExpect(jsonPath("$.status").value("AUTHORIZED"))
                .andExpect(jsonPath("$.at").exists());

        LEDGER.verify(postRequestedFor(urlEqualTo("/ledger/holds"))
                .withRequestBody(equalToJson(
                        """
                        {"holdId":"%s","cardAccountId":"%s","merchantAccountId":"%s","amount":"60.00"}
                        """.formatted(IdempotencyKeys.transactionId(ADMIN, key), cardId, MERCHANT), true, true)));
    }

    @Test
    void authorize_makesSureTheMerchantHasALedgerAccount() throws Exception {
        stubLedger("POST", "/ledger/holds", 201, "{}");
        // The context is shared with the other tests, and the initializer remembers it has run.
        ReflectionTestUtils.setField(merchantAccounts, "done", false);

        asAdmin("/admin/card-authorizations", key(), authorizeBody("5.00")).andExpect(status().isCreated());

        LEDGER.verify(postRequestedFor(urlEqualTo("/ledger/accounts"))
                .withRequestBody(
                        equalToJson("{\"accountId\":\"" + MERCHANT + "\",\"type\":\"MERCHANT\"}", true, true)));
    }

    @Test
    void capture_returns201WithTheLedgerPostingTime() throws Exception {
        UUID hold = UUID.randomUUID();
        stubLedger("POST", "/ledger/holds/" + hold + "/capture", 201, POSTING);
        String key = key();

        asAdmin("/admin/card-authorizations/" + hold + "/capture", key, amountBody("45.00"))
                .andExpect(status().isCreated())
                .andExpect(jsonPath("$.transactionId")
                        .value(IdempotencyKeys.transactionId(ADMIN, key).toString()))
                .andExpect(jsonPath("$.status").value("CAPTURED"))
                .andExpect(jsonPath("$.at").value("2026-12-12T10:00:00.123Z"));

        LEDGER.verify(postRequestedFor(urlEqualTo("/ledger/holds/" + hold + "/capture"))
                .withRequestBody(equalToJson("""
                        {"transactionId":"%s","amount":"45.00"}
                        """.formatted(IdempotencyKeys.transactionId(ADMIN, key)), true, true)));
    }

    @Test
    void void_returns200() throws Exception {
        UUID hold = UUID.randomUUID();
        stubLedger("POST", "/ledger/holds/" + hold + "/void", 200, "{}");

        asAdmin("/admin/card-authorizations/" + hold + "/void", key(), "")
                .andExpect(status().isOk())
                .andExpect(jsonPath("$.authorizationId").value(hold.toString()))
                .andExpect(jsonPath("$.status").value("VOIDED"));
    }

    @Test
    void refund_returns201AndNamesTheCaptureToUndo() throws Exception {
        UUID capture = UUID.randomUUID();
        stubLedger("POST", "/ledger/refunds", 201, POSTING);
        String key = key();

        asAdmin("/admin/card-captures/" + capture + "/refunds", key, amountBody("10.00"))
                .andExpect(status().isCreated())
                .andExpect(jsonPath("$.transactionId")
                        .value(IdempotencyKeys.transactionId(ADMIN, key).toString()))
                .andExpect(jsonPath("$.status").value("REFUNDED"))
                .andExpect(jsonPath("$.at").value("2026-12-12T10:00:00.123Z"));

        LEDGER.verify(postRequestedFor(urlEqualTo("/ledger/refunds"))
                .withRequestBody(
                        equalToJson("""
                        {"transactionId":"%s","captureTransactionId":"%s","amount":"10.00"}
                        """.formatted(IdempotencyKeys.transactionId(ADMIN, key), capture), true, true)));
    }

    // ---- access and input ----

    @Test
    void everyRoute_withoutIdempotencyKey_returns400() throws Exception {
        UUID id = UUID.randomUUID();
        asAdmin("/admin/card-authorizations", null, authorizeBody("1.00")).andExpect(status().isBadRequest());
        asAdmin("/admin/card-authorizations/" + id + "/capture", null, amountBody("1.00"))
                .andExpect(status().isBadRequest());
        asAdmin("/admin/card-authorizations/" + id + "/void", null, "").andExpect(status().isBadRequest());
        asAdmin("/admin/card-captures/" + id + "/refunds", null, amountBody("1.00"))
                .andExpect(status().isBadRequest());
    }

    @Test
    void everyRoute_withAUserToken_returns403() throws Exception {
        String user = JwtTestHelper.tokenFor(UUID.randomUUID());
        UUID id = UUID.randomUUID();
        call("/admin/card-authorizations", key(), authorizeBody("1.00"), user).andExpect(status().isForbidden());
        call("/admin/card-authorizations/" + id + "/capture", key(), amountBody("1.00"), user)
                .andExpect(status().isForbidden());
        call("/admin/card-authorizations/" + id + "/void", key(), "", user).andExpect(status().isForbidden());
        call("/admin/card-captures/" + id + "/refunds", key(), amountBody("1.00"), user)
                .andExpect(status().isForbidden());
        assertThat(LEDGER.getAllServeEvents().stream()
                        .filter(e -> e.getRequest().getUrl().contains("holds")))
                .isEmpty();
    }

    @Test
    void invalidAmounts_return422InvalidAmount() throws Exception {
        for (String amount : new String[] {"0.00", "10.5", "-1.00"}) {
            asAdmin("/admin/card-authorizations", key(), authorizeBody(amount))
                    .andExpect(status().isUnprocessableContent())
                    .andExpect(jsonPath("$.errors[0].code").value("INVALID_AMOUNT"));
            asAdmin("/admin/card-authorizations/" + UUID.randomUUID() + "/capture", key(), amountBody(amount))
                    .andExpect(status().isUnprocessableContent())
                    .andExpect(jsonPath("$.errors[0].code").value("INVALID_AMOUNT"));
            asAdmin("/admin/card-captures/" + UUID.randomUUID() + "/refunds", key(), amountBody(amount))
                    .andExpect(status().isUnprocessableContent())
                    .andExpect(jsonPath("$.errors[0].code").value("INVALID_AMOUNT"));
        }
    }

    @Test
    void authorize_withAnUnknownCard_returns422BeforeCallingTheLedger() throws Exception {
        String body =
                "{\"cardId\":\"%s\",\"merchantId\":\"%s\",\"amount\":\"1.00\"}".formatted(UUID.randomUUID(), MERCHANT);

        asAdmin("/admin/card-authorizations", key(), body)
                .andExpect(status().isUnprocessableContent())
                .andExpect(jsonPath("$.errors[0].code").value("CARD_NOT_FOUND"));

        LEDGER.verify(0, postRequestedFor(urlEqualTo("/ledger/holds")));
    }

    @Test
    void authorize_withAnUnknownMerchant_returns422BeforeCallingTheLedger() throws Exception {
        String body =
                "{\"cardId\":\"%s\",\"merchantId\":\"%s\",\"amount\":\"1.00\"}".formatted(cardId, UUID.randomUUID());

        asAdmin("/admin/card-authorizations", key(), body)
                .andExpect(status().isUnprocessableContent())
                .andExpect(jsonPath("$.errors[0].code").value("MERCHANT_NOT_FOUND"));

        LEDGER.verify(0, postRequestedFor(urlEqualTo("/ledger/holds")));
    }

    // ---- idempotency ----

    @Test
    void replay_returnsTheSameBytesAndCallsTheLedgerOnce() throws Exception {
        stubLedger("POST", "/ledger/holds", 201, "{}");
        String key = key();

        String first = asAdmin("/admin/card-authorizations", key, authorizeBody("60.00"))
                .andExpect(status().isCreated())
                .andReturn()
                .getResponse()
                .getContentAsString();
        String second = asAdmin("/admin/card-authorizations", key, authorizeBody("60.00"))
                .andExpect(status().isCreated())
                .andReturn()
                .getResponse()
                .getContentAsString();

        assertThat(second).isEqualTo(first);
        LEDGER.verify(1, postRequestedFor(urlEqualTo("/ledger/holds")));
    }

    @Test
    void sameKeyWithADifferentAmount_returns422Mismatch() throws Exception {
        stubLedger("POST", "/ledger/holds", 201, "{}");
        String key = key();
        asAdmin("/admin/card-authorizations", key, authorizeBody("60.00")).andExpect(status().isCreated());

        asAdmin("/admin/card-authorizations", key, authorizeBody("61.00"))
                .andExpect(status().isUnprocessableContent())
                .andExpect(jsonPath("$.errors[0].code").value("IDEMPOTENCY_KEY_MISMATCH"));
    }

    @Test
    void sameKeyOnADifferentAuthorization_returns422Mismatch() throws Exception {
        UUID first = UUID.randomUUID();
        UUID second = UUID.randomUUID();
        stubLedger("POST", "/ledger/holds/" + first + "/capture", 201, POSTING);
        String key = key();
        asAdmin("/admin/card-authorizations/" + first + "/capture", key, amountBody("5.00"))
                .andExpect(status().isCreated());

        asAdmin("/admin/card-authorizations/" + second + "/capture", key, amountBody("5.00"))
                .andExpect(status().isUnprocessableContent())
                .andExpect(jsonPath("$.errors[0].code").value("IDEMPOTENCY_KEY_MISMATCH"));
    }

    @Test
    void sameKeyOnADifferentOperation_returns422Mismatch() throws Exception {
        UUID id = UUID.randomUUID();
        stubLedger("POST", "/ledger/holds/" + id + "/capture", 201, POSTING);
        String key = key();
        asAdmin("/admin/card-authorizations/" + id + "/capture", key, amountBody("5.00"))
                .andExpect(status().isCreated());

        asAdmin("/admin/card-captures/" + id + "/refunds", key, amountBody("5.00"))
                .andExpect(status().isUnprocessableContent())
                .andExpect(jsonPath("$.errors[0].code").value("IDEMPOTENCY_KEY_MISMATCH"));
    }

    // ---- ledger answers ----

    @Test
    void ledgerRejection_passesItsStatusAndCodeThrough() throws Exception {
        stubLedger("POST", "/ledger/holds", 422, "{\"code\":\"INSUFFICIENT_CREDIT\",\"message\":\"over the limit\"}");

        asAdmin("/admin/card-authorizations", key(), authorizeBody("9999.00"))
                .andExpect(status().isUnprocessableContent())
                .andExpect(jsonPath("$.errors[0].code").value("INSUFFICIENT_CREDIT"));

        UUID unknown = UUID.randomUUID();
        stubLedger("POST", "/ledger/holds/" + unknown + "/capture", 404, "{\"code\":\"HOLD_NOT_FOUND\"}");
        asAdmin("/admin/card-authorizations/" + unknown + "/capture", key(), amountBody("1.00"))
                .andExpect(status().isNotFound())
                .andExpect(jsonPath("$.errors[0].code").value("HOLD_NOT_FOUND"));

        UUID conflict = UUID.randomUUID();
        stubLedger("POST", "/ledger/holds/" + conflict + "/void", 409, "{\"code\":\"HOLD_NOT_ACTIVE\"}");
        asAdmin("/admin/card-authorizations/" + conflict + "/void", key(), "")
                .andExpect(status().isConflict())
                .andExpect(jsonPath("$.errors[0].code").value("HOLD_NOT_ACTIVE"));
    }

    @Test
    void ledgerDown_returns503AndTheKeyCanBeRetried() throws Exception {
        LEDGER.stubFor(com.github.tomakehurst.wiremock.client.WireMock.post(urlEqualTo("/ledger/holds"))
                .willReturn(aResponse().withFault(Fault.CONNECTION_RESET_BY_PEER)));
        String key = key();

        asAdmin("/admin/card-authorizations", key, authorizeBody("5.00"))
                .andExpect(status().isServiceUnavailable())
                .andExpect(header().exists("Retry-After"));

        stubLedger("POST", "/ledger/holds", 201, "{}");
        asAdmin("/admin/card-authorizations", key, authorizeBody("5.00")).andExpect(status().isCreated());
    }

    // ---- a key left PENDING by a crashed attempt ----

    private void insertPending(String key, String fingerprint) {
        Instant now = Instant.now();
        idempotencyRepository.insertPending(new IdempotencyRecord(
                key, ADMIN, fingerprint, IdempotencyStatus.PENDING, null, null, now, now.plus(24, ChronoUnit.HOURS)));
    }

    @Test
    void pendingAuthorize_isRecoveredFromTheLedgerHold() throws Exception {
        String key = key();
        UUID hold = IdempotencyKeys.transactionId(ADMIN, key);
        insertPending(
                key,
                RequestFingerprint.ofCardOperation(
                        "AUTHORIZE",
                        null,
                        UUID.fromString(cardId),
                        UUID.fromString(MERCHANT),
                        new BigDecimal("60.00")));
        stubLedger("GET", "/ledger/holds/" + hold, 200, """
                {"holdId":"%s","cardAccountId":"%s","merchantAccountId":"%s","amount":"60.00",
                 "capturedAmount":"0.00","status":"ACTIVE","expiresAt":"2026-12-20T10:00:00Z"}
                """.formatted(hold, cardId, MERCHANT));

        asAdmin("/admin/card-authorizations", key, authorizeBody("60.00"))
                .andExpect(status().isCreated())
                .andExpect(jsonPath("$.authorizationId").value(hold.toString()))
                .andExpect(jsonPath("$.status").value("AUTHORIZED"));

        LEDGER.verify(0, postRequestedFor(urlEqualTo("/ledger/holds")));
    }

    @Test
    void pendingCapture_isRecoveredFromTheLedgerTransaction() throws Exception {
        String key = key();
        UUID hold = UUID.randomUUID();
        UUID transaction = IdempotencyKeys.transactionId(ADMIN, key);
        insertPending(key, RequestFingerprint.ofCardOperation("CAPTURE", hold, null, null, new BigDecimal("45.00")));
        stubLedger("GET", "/admin/ledger/transactions/" + transaction, 200, POSTING);

        asAdmin("/admin/card-authorizations/" + hold + "/capture", key, amountBody("45.00"))
                .andExpect(status().isCreated())
                .andExpect(jsonPath("$.transactionId").value(transaction.toString()))
                .andExpect(jsonPath("$.status").value("CAPTURED"))
                .andExpect(jsonPath("$.at").value("2026-12-12T10:00:00.123Z"));
    }

    @Test
    void pendingRefund_isRecoveredFromTheLedgerTransaction() throws Exception {
        String key = key();
        UUID capture = UUID.randomUUID();
        UUID transaction = IdempotencyKeys.transactionId(ADMIN, key);
        insertPending(key, RequestFingerprint.ofCardOperation("REFUND", capture, null, null, new BigDecimal("10.00")));
        stubLedger("GET", "/admin/ledger/transactions/" + transaction, 200, POSTING);

        asAdmin("/admin/card-captures/" + capture + "/refunds", key, amountBody("10.00"))
                .andExpect(status().isCreated())
                .andExpect(jsonPath("$.status").value("REFUNDED"));
    }

    @Test
    void pendingVoid_isRecoveredWhenTheLedgerHoldIsVoided() throws Exception {
        String key = key();
        UUID hold = UUID.randomUUID();
        insertPending(key, RequestFingerprint.ofCardOperation("VOID", hold, null, null, null));
        stubLedger("GET", "/ledger/holds/" + hold, 200, """
                {"holdId":"%s","cardAccountId":"%s","merchantAccountId":"%s","amount":"60.00",
                 "capturedAmount":"0.00","status":"VOIDED","expiresAt":"2026-12-20T10:00:00Z"}
                """.formatted(hold, cardId, MERCHANT));

        asAdmin("/admin/card-authorizations/" + hold + "/void", key, "")
                .andExpect(status().isOk())
                .andExpect(jsonPath("$.status").value("VOIDED"));
    }

    @Test
    void pendingAuthorize_theLedgerNeverSaw_returns409InProgress() throws Exception {
        String key = key();
        insertPending(
                key,
                RequestFingerprint.ofCardOperation(
                        "AUTHORIZE",
                        null,
                        UUID.fromString(cardId),
                        UUID.fromString(MERCHANT),
                        new BigDecimal("60.00")));
        stubLedger(
                "GET",
                "/ledger/holds/" + IdempotencyKeys.transactionId(ADMIN, key),
                404,
                "{\"code\":\"HOLD_NOT_FOUND\"}");

        asAdmin("/admin/card-authorizations", key, authorizeBody("60.00"))
                .andExpect(status().isConflict())
                .andExpect(jsonPath("$.code").value("IN_PROGRESS"));
    }
}
