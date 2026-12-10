package com.ledger.wallet.api.controller;

import static com.github.tomakehurst.wiremock.client.WireMock.aResponse;
import static com.github.tomakehurst.wiremock.client.WireMock.urlEqualTo;
import static org.assertj.core.api.Assertions.assertThat;
import static org.springframework.test.web.servlet.request.MockMvcRequestBuilders.post;
import static org.springframework.test.web.servlet.result.MockMvcResultMatchers.*;

import com.github.tomakehurst.wiremock.WireMockServer;
import com.github.tomakehurst.wiremock.http.Fault;
import com.ledger.wallet.support.BaseIntegrationTest;
import com.ledger.wallet.support.JwtTestHelper;
import java.util.Map;
import java.util.UUID;
import org.junit.jupiter.api.BeforeEach;
import org.junit.jupiter.api.Test;
import org.springframework.beans.factory.annotation.Autowired;
import org.springframework.http.MediaType;
import org.springframework.jdbc.core.namedparam.MapSqlParameterSource;
import org.springframework.jdbc.core.namedparam.NamedParameterJdbcTemplate;
import org.springframework.test.context.DynamicPropertyRegistry;
import org.springframework.test.context.DynamicPropertySource;

// WireMock stands in for the Projection Service; the real rebuild is the e2e suite's job.
class AdminControllerIT extends BaseIntegrationTest {

    private static final WireMockServer PROJECTION = new WireMockServer(0);

    static {
        PROJECTION.start();
    }

    @Autowired
    private NamedParameterJdbcTemplate jdbcTemplate;

    @DynamicPropertySource
    static void projectionServiceUrl(DynamicPropertyRegistry registry) {
        registry.add("projection.service.url", PROJECTION::baseUrl);
    }

    @BeforeEach
    void setUp() {
        PROJECTION.resetAll();
    }

    private UUID createWallet(String token) throws Exception {
        String body = mockMvc.perform(post("/wallets")
                        .header("Authorization", "Bearer " + token)
                        .contentType(MediaType.APPLICATION_JSON)
                        .content("{\"currency\":\"USD\"}"))
                .andExpect(status().isCreated())
                .andReturn()
                .getResponse()
                .getContentAsString();
        return UUID.fromString(objectMapper.readTree(body).get("walletId").asText());
    }

    private void stubUpstreamRebuild(UUID walletId, String balance, int entriesApplied) {
        PROJECTION.stubFor(com.github.tomakehurst.wiremock.client.WireMock.post(
                        urlEqualTo("/admin/projections/" + walletId + "/rebuild"))
                .willReturn(aResponse()
                        .withStatus(200)
                        .withHeader("Content-Type", "application/json")
                        .withBody("""
                                {
                                  "walletId": "%s",
                                  "balance": "%s",
                                  "entriesApplied": %d,
                                  "rebuiltAt": "2026-05-19T14:23:00.123Z"
                                }
                                """.formatted(walletId, balance, entriesApplied))));
    }

    private long auditRowCount(UUID walletId, String action) {
        return jdbcTemplate.queryForObject(
                """
                SELECT COUNT(*)
                  FROM wallet_db.wallet_audit_log
                 WHERE wallet_id = :walletId AND action = :action
                """, new MapSqlParameterSource().addValue("walletId", walletId).addValue("action", action), Long.class);
    }

    @Test
    void rebuild_adminToken_returns200AndWritesAuditRow() throws Exception {
        UUID adminId = UUID.randomUUID();
        String adminToken = JwtTestHelper.adminTokenFor(adminId);
        UUID walletId = createWallet(adminToken);
        stubUpstreamRebuild(walletId, "300.00", 2);

        String responseBody = mockMvc.perform(post("/admin/projections/{walletId}/rebuild", walletId)
                        .header("Authorization", "Bearer " + adminToken))
                .andExpect(status().isOk())
                .andExpect(jsonPath("$.walletId").value(walletId.toString()))
                .andExpect(jsonPath("$.entriesApplied").value(2))
                .andReturn()
                .getResponse()
                .getContentAsString();

        // A bare JSON number, so compare numerically.
        var balance = objectMapper.readTree(responseBody).get("balance").decimalValue();
        assertThat(balance).isEqualByComparingTo("300.00");

        assertThat(auditRowCount(walletId, "PROJECTION_REBUILD")).isEqualTo(1);
    }

    // Both state columns NULL: this is not a status transition.
    @Test
    void rebuild_adminToken_auditRowHasNullStates() throws Exception {
        UUID adminId = UUID.randomUUID();
        String adminToken = JwtTestHelper.adminTokenFor(adminId);
        UUID walletId = createWallet(adminToken);
        stubUpstreamRebuild(walletId, "0.00", 0);

        mockMvc.perform(post("/admin/projections/{walletId}/rebuild", walletId)
                        .header("Authorization", "Bearer " + adminToken))
                .andExpect(status().isOk());

        Map<String, Object> row =
                jdbcTemplate.queryForMap("""
                SELECT actor_id,
                       before_state IS NULL AS before_is_null,
                       after_state  IS NULL AS after_is_null
                  FROM wallet_db.wallet_audit_log
                 WHERE wallet_id = :walletId AND action = 'PROJECTION_REBUILD'
                """, new MapSqlParameterSource().addValue("walletId", walletId));
        assertThat(row.get("actor_id")).isEqualTo(adminId);
        assertThat(row.get("before_is_null")).isEqualTo(Boolean.TRUE);
        assertThat(row.get("after_is_null")).isEqualTo(Boolean.TRUE);
    }

    @Test
    void rebuild_userToken_returns403AndNeverCallsUpstream() throws Exception {
        UUID userId = UUID.randomUUID();
        UUID walletId = createWallet(JwtTestHelper.adminTokenFor(UUID.randomUUID()));

        mockMvc.perform(post("/admin/projections/{walletId}/rebuild", walletId)
                        .header("Authorization", "Bearer " + JwtTestHelper.tokenFor(userId)))
                .andExpect(status().isForbidden());

        assertThat(auditRowCount(walletId, "PROJECTION_REBUILD")).isZero();
    }

    @Test
    void rebuild_noToken_returns401() throws Exception {
        mockMvc.perform(post("/admin/projections/{walletId}/rebuild", UUID.randomUUID()))
                .andExpect(status().isUnauthorized());
    }

    @Test
    void rebuild_unknownWallet_returns404AndNeverCallsUpstream() throws Exception {
        String adminToken = JwtTestHelper.adminTokenFor(UUID.randomUUID());
        UUID unknownWalletId = UUID.randomUUID();

        mockMvc.perform(post("/admin/projections/{walletId}/rebuild", unknownWalletId)
                        .header("Authorization", "Bearer " + adminToken))
                .andExpect(status().isNotFound());

        PROJECTION.verify(
                0,
                com.github.tomakehurst.wiremock.client.WireMock.postRequestedFor(
                        urlEqualTo("/admin/projections/" + unknownWalletId + "/rebuild")));
    }

    // NFR-AVAIL-4: 503 + Retry-After, never 500 or a silent 404.
    @Test
    void rebuild_projectionServiceDown_returns503WithRetryAfter() throws Exception {
        String adminToken = JwtTestHelper.adminTokenFor(UUID.randomUUID());
        UUID walletId = createWallet(adminToken);
        PROJECTION.stubFor(com.github.tomakehurst.wiremock.client.WireMock.post(
                        urlEqualTo("/admin/projections/" + walletId + "/rebuild"))
                .willReturn(aResponse().withStatus(500)));

        mockMvc.perform(post("/admin/projections/{walletId}/rebuild", walletId)
                        .header("Authorization", "Bearer " + adminToken))
                .andExpect(status().isServiceUnavailable())
                .andExpect(header().string("Retry-After", "2"))
                .andExpect(jsonPath("$.code").value("PROJECTION_UNAVAILABLE"));

        assertThat(auditRowCount(walletId, "PROJECTION_REBUILD")).isZero();
    }

    // Not PROJECTION.stop(): a restart rebinds to a new random port, orphaning the RestClient
    // bean the cached Spring context already built.
    @Test
    void rebuild_projectionServiceUnreachable_returns503() throws Exception {
        String adminToken = JwtTestHelper.adminTokenFor(UUID.randomUUID());
        UUID walletId = createWallet(adminToken);
        PROJECTION.stubFor(com.github.tomakehurst.wiremock.client.WireMock.post(
                        urlEqualTo("/admin/projections/" + walletId + "/rebuild"))
                .willReturn(aResponse().withFault(Fault.CONNECTION_RESET_BY_PEER)));

        mockMvc.perform(post("/admin/projections/{walletId}/rebuild", walletId)
                        .header("Authorization", "Bearer " + adminToken))
                .andExpect(status().isServiceUnavailable())
                .andExpect(jsonPath("$.code").value("PROJECTION_UNAVAILABLE"));
    }
}
