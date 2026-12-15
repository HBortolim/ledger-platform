package com.ledger.wallet.api.controller;

import static com.github.tomakehurst.wiremock.client.WireMock.aResponse;
import static com.github.tomakehurst.wiremock.client.WireMock.equalToJson;
import static com.github.tomakehurst.wiremock.client.WireMock.postRequestedFor;
import static com.github.tomakehurst.wiremock.client.WireMock.urlEqualTo;
import static com.github.tomakehurst.wiremock.client.WireMock.urlPathEqualTo;
import static org.assertj.core.api.Assertions.assertThat;
import static org.springframework.test.web.servlet.request.MockMvcRequestBuilders.get;
import static org.springframework.test.web.servlet.request.MockMvcRequestBuilders.post;
import static org.springframework.test.web.servlet.result.MockMvcResultMatchers.*;

import com.github.tomakehurst.wiremock.WireMockServer;
import com.github.tomakehurst.wiremock.http.Fault;
import com.ledger.wallet.support.BaseIntegrationTest;
import com.ledger.wallet.support.JwtTestHelper;
import java.util.UUID;
import org.junit.jupiter.api.BeforeEach;
import org.junit.jupiter.api.Test;
import org.springframework.http.MediaType;
import org.springframework.test.context.DynamicPropertyRegistry;
import org.springframework.test.context.DynamicPropertySource;

// WireMock stands in for the Ledger Service, as in TransferControllerIT.
class CardControllerIT extends BaseIntegrationTest {

    private static final WireMockServer LEDGER = new WireMockServer(0);

    static {
        LEDGER.start();
    }

    @DynamicPropertySource
    static void ledgerServiceUrl(DynamicPropertyRegistry registry) {
        registry.add("ledger.service.url", LEDGER::baseUrl);
    }

    @BeforeEach
    void setUp() {
        LEDGER.resetAll();
    }

    private void stubAccountCreated(int status) {
        LEDGER.stubFor(com.github.tomakehurst.wiremock.client.WireMock.post(urlEqualTo("/ledger/accounts"))
                .willReturn(aResponse()
                        .withStatus(status)
                        .withHeader("Content-Type", "application/json")
                        .withBody("{\"accountId\":\"x\",\"type\":\"CARD\",\"balance\":\"0.00\",\"held\":\"0.00\"}")));
    }

    private void stubAccount(String cardId, String balance, String held, String available) {
        LEDGER.stubFor(com.github.tomakehurst.wiremock.client.WireMock.get(urlEqualTo("/ledger/accounts/" + cardId))
                .willReturn(aResponse()
                        .withStatus(200)
                        .withHeader("Content-Type", "application/json")
                        .withBody("""
                                {"accountId":"%s","type":"CARD","balance":"%s","minimumBalance":"-5000.00",
                                 "held":"%s","available":"%s"}
                                """.formatted(cardId, balance, held, available))));
    }

    private String auth(UUID userId) {
        return "Bearer " + JwtTestHelper.tokenFor(userId);
    }

    private String createCard(UUID userId, int expectedStatus) throws Exception {
        String body = mockMvc.perform(post("/cards").header("Authorization", auth(userId)))
                .andExpect(status().is(expectedStatus))
                .andReturn()
                .getResponse()
                .getContentAsString();
        return objectMapper.readTree(body).get("cardId").asText();
    }

    @Test
    void createCard_returns201AndSendsTheDefaultLimitToTheLedger() throws Exception {
        stubAccountCreated(201);
        UUID userId = UUID.randomUUID();

        mockMvc.perform(post("/cards").header("Authorization", auth(userId)))
                .andExpect(status().isCreated())
                .andExpect(jsonPath("$.cardId").exists())
                .andExpect(jsonPath("$.creditLimit").value(5000.00));

        LEDGER.verify(postRequestedFor(urlEqualTo("/ledger/accounts")).withRequestBody(equalToJson("""
                        {"type":"CARD","creditLimit":"5000.00"}
                        """, true, true)));
    }

    @Test
    void createCard_whenTheUserAlreadyHasOne_returns200WithTheSameId() throws Exception {
        stubAccountCreated(201);
        UUID userId = UUID.randomUUID();
        String first = createCard(userId, 201);

        stubAccountCreated(200);
        String second = createCard(userId, 200);

        assertThat(second).isEqualTo(first);
    }

    @Test
    void createCard_whenTheLedgerIsDown_returns503WithRetryAfterAndARetrySucceeds() throws Exception {
        LEDGER.stubFor(com.github.tomakehurst.wiremock.client.WireMock.post(urlEqualTo("/ledger/accounts"))
                .willReturn(aResponse().withFault(Fault.CONNECTION_RESET_BY_PEER)));
        UUID userId = UUID.randomUUID();

        mockMvc.perform(post("/cards").header("Authorization", auth(userId)))
                .andExpect(status().isServiceUnavailable())
                .andExpect(header().exists("Retry-After"));

        stubAccountCreated(201);
        mockMvc.perform(post("/cards").header("Authorization", auth(userId)))
                .andExpect(status().is2xxSuccessful())
                .andExpect(jsonPath("$.cardId").exists());
        LEDGER.verify(2, postRequestedFor(urlEqualTo("/ledger/accounts")));
    }

    @Test
    void getCard_showsWhatIsOwedHeldAndAvailable() throws Exception {
        stubAccountCreated(201);
        UUID userId = UUID.randomUUID();
        String cardId = createCard(userId, 201);
        stubAccount(cardId, "-45.00", "10.00", "4945.00");

        mockMvc.perform(get("/cards/{id}", cardId).header("Authorization", auth(userId)))
                .andExpect(status().isOk())
                .andExpect(jsonPath("$.cardId").value(cardId))
                .andExpect(jsonPath("$.currency").value("USD"))
                .andExpect(jsonPath("$.creditLimit").value(5000.00))
                .andExpect(jsonPath("$.owed").value(45.00))
                .andExpect(jsonPath("$.held").value(10.00))
                .andExpect(jsonPath("$.available").value(4945.00));
    }

    @Test
    void getCard_owesNothingWhenTheBalanceIsPositive() throws Exception {
        stubAccountCreated(201);
        UUID userId = UUID.randomUUID();
        String cardId = createCard(userId, 201);
        stubAccount(cardId, "5.00", "0.00", "5005.00");

        mockMvc.perform(get("/cards/{id}", cardId).header("Authorization", auth(userId)))
                .andExpect(status().isOk())
                .andExpect(jsonPath("$.owed").value(0.00));
    }

    @Test
    void getCard_ofAnotherUser_isForbidden() throws Exception {
        stubAccountCreated(201);
        String cardId = createCard(UUID.randomUUID(), 201);
        stubAccount(cardId, "0.00", "0.00", "5000.00");

        mockMvc.perform(get("/cards/{id}", cardId).header("Authorization", auth(UUID.randomUUID())))
                .andExpect(status().isForbidden());
    }

    @Test
    void getCard_thatDoesNotExist_looksLikeSomeoneElsesCard() throws Exception {
        mockMvc.perform(get("/cards/{id}", UUID.randomUUID()).header("Authorization", auth(UUID.randomUUID())))
                .andExpect(status().isForbidden());
    }

    @Test
    void getCard_whenTheLedgerIsDown_returns503() throws Exception {
        stubAccountCreated(201);
        UUID userId = UUID.randomUUID();
        String cardId = createCard(userId, 201);
        LEDGER.stubFor(com.github.tomakehurst.wiremock.client.WireMock.get(urlPathEqualTo("/ledger/accounts/" + cardId))
                .willReturn(aResponse().withFault(Fault.CONNECTION_RESET_BY_PEER)));

        mockMvc.perform(get("/cards/{id}", cardId).header("Authorization", auth(userId)))
                .andExpect(status().isServiceUnavailable())
                .andExpect(header().exists("Retry-After"));
    }

    @Test
    void cardEndpoints_requireAToken() throws Exception {
        mockMvc.perform(post("/cards")).andExpect(status().isUnauthorized());
        mockMvc.perform(get("/cards/{id}", UUID.randomUUID())).andExpect(status().isUnauthorized());
        mockMvc.perform(get("/merchants")).andExpect(status().isUnauthorized());
    }

    @Test
    void merchants_listsTheThreeSeededOnes() throws Exception {
        mockMvc.perform(get("/merchants").header("Authorization", auth(UUID.randomUUID())))
                .andExpect(status().isOk())
                .andExpect(jsonPath("$.length()").value(3))
                .andExpect(jsonPath("$[0].merchantId").value("20000000-0000-0000-0000-000000000001"))
                .andExpect(jsonPath("$[0].name").value("Volt Electronics"))
                .andExpect(jsonPath("$[0].category").value("ELECTRONICS"))
                .andExpect(jsonPath("$[1].name").value("Page Turner"))
                .andExpect(jsonPath("$[1].category").value("BOOKS"))
                .andExpect(jsonPath("$[2].name").value("Green Basket"))
                .andExpect(jsonPath("$[2].category").value("GROCERIES"));
    }

    @Test
    void aCardIdIsNotATransferSource_orDestination() throws Exception {
        stubAccountCreated(201);
        UUID userId = UUID.randomUUID();
        String cardId = createCard(userId, 201);
        String walletBody = mockMvc.perform(post("/wallets")
                        .header("Authorization", auth(userId))
                        .contentType(MediaType.APPLICATION_JSON)
                        .content("{\"currency\":\"USD\"}"))
                .andExpect(status().isCreated())
                .andReturn()
                .getResponse()
                .getContentAsString();
        String walletId = objectMapper.readTree(walletBody).get("walletId").asText();

        mockMvc.perform(post("/transfers")
                        .header("Authorization", auth(userId))
                        .contentType(MediaType.APPLICATION_JSON)
                        .content("{\"sourceWalletId\":\"%s\",\"destinationWalletId\":\"%s\",\"amount\":\"10.00\"}"
                                .formatted(cardId, walletId)))
                .andExpect(status().isForbidden());

        mockMvc.perform(post("/transfers")
                        .header("Authorization", auth(userId))
                        .contentType(MediaType.APPLICATION_JSON)
                        .content("{\"sourceWalletId\":\"%s\",\"destinationWalletId\":\"%s\",\"amount\":\"10.00\"}"
                                .formatted(walletId, cardId)))
                .andExpect(status().isUnprocessableContent())
                .andExpect(jsonPath("$.errors[0].code").value("WALLET_NOT_ACTIVE"));
    }
}
