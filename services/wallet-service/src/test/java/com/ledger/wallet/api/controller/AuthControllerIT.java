package com.ledger.wallet.api.controller;

import static org.assertj.core.api.Assertions.assertThat;
import static org.springframework.test.web.servlet.request.MockMvcRequestBuilders.post;
import static org.springframework.test.web.servlet.result.MockMvcResultMatchers.*;

import com.ledger.wallet.infrastructure.security.DemoUserSeeder;
import com.ledger.wallet.support.BaseIntegrationTest;
import com.ledger.wallet.support.JwtTestHelper;
import io.jsonwebtoken.Jwts;
import java.util.UUID;
import org.junit.jupiter.api.Test;
import org.springframework.beans.factory.annotation.Autowired;
import org.springframework.http.MediaType;
import org.springframework.jdbc.core.JdbcTemplate;
import org.springframework.test.context.TestPropertySource;

@TestPropertySource(properties = "auth.demo-password=demo-password")
class AuthControllerIT extends BaseIntegrationTest {

    private static final UUID ANA = UUID.fromString("10000000-0000-0000-0000-000000000001");
    private static final UUID ADMIN = UUID.fromString("10000000-0000-0000-0000-000000000003");

    @Autowired
    private JdbcTemplate jdbc;

    @Autowired
    private DemoUserSeeder seeder;

    private String loginBody(String email, String password) {
        return "{\"email\": \"" + email + "\", \"password\": \"" + password + "\"}";
    }

    private String login(String email, String password) throws Exception {
        String body = mockMvc.perform(post("/auth/login")
                        .contentType(MediaType.APPLICATION_JSON)
                        .content(loginBody(email, password)))
                .andExpect(status().isOk())
                .andReturn()
                .getResponse()
                .getContentAsString();
        return objectMapper.readTree(body).get("token").asString();
    }

    @Test
    void login_correctPassword_returnsTokenThatCreatesAWallet() throws Exception {
        mockMvc.perform(post("/auth/login")
                        .contentType(MediaType.APPLICATION_JSON)
                        .content(loginBody("ana@example.com", "demo-password")))
                .andExpect(status().isOk())
                .andExpect(jsonPath("$.token").isNotEmpty())
                .andExpect(jsonPath("$.expiresInSeconds").value(3600));

        String token = login("ana@example.com", "demo-password");
        mockMvc.perform(post("/wallets")
                        .header("Authorization", "Bearer " + token)
                        .contentType(MediaType.APPLICATION_JSON)
                        .content("{\"currency\": \"USD\"}"))
                .andExpect(status().isCreated());
    }

    @Test
    void login_tokenCarriesTheSeededIdentityAndAnExpiryOneHourAhead() throws Exception {
        String token = login("ana@example.com", "demo-password");

        var claims = Jwts.parser()
                .verifyWith(JwtTestHelper.publicKey())
                .build()
                .parseSignedClaims(token)
                .getPayload();
        assertThat(claims.getSubject()).isEqualTo(ANA.toString());
        assertThat(claims.get("role", String.class)).isEqualTo("user");
        assertThat(claims.getExpiration().getTime() - claims.getIssuedAt().getTime())
                .isEqualTo(3_600_000L);
    }

    @Test
    void login_adminToken_passesAnAdminRouteWhileAUserTokenDoesNot() throws Exception {
        String adminToken = login("admin@example.com", "demo-password");
        String userToken = login("ana@example.com", "demo-password");
        String route = "/admin/projections/" + UUID.randomUUID() + "/rebuild";

        mockMvc.perform(post(route).header("Authorization", "Bearer " + userToken))
                .andExpect(status().isForbidden());
        int adminStatus = mockMvc.perform(post(route).header("Authorization", "Bearer " + adminToken))
                .andReturn()
                .getResponse()
                .getStatus();
        assertThat(adminStatus).isNotIn(401, 403);

        var claims = Jwts.parser()
                .verifyWith(JwtTestHelper.publicKey())
                .build()
                .parseSignedClaims(adminToken)
                .getPayload();
        assertThat(claims.getSubject()).isEqualTo(ADMIN.toString());
    }

    @Test
    void login_emailIsTrimmedAndCaseInsensitive() throws Exception {
        login("  ANA@Example.com ", "demo-password");
    }

    @Test
    void login_wrongPasswordAndUnknownEmail_haveIdentical401Bodies() throws Exception {
        String wrongPassword = mockMvc.perform(post("/auth/login")
                        .contentType(MediaType.APPLICATION_JSON)
                        .content(loginBody("ana@example.com", "not-the-password")))
                .andExpect(status().isUnauthorized())
                .andReturn()
                .getResponse()
                .getContentAsString();
        String unknownEmail = mockMvc.perform(post("/auth/login")
                        .contentType(MediaType.APPLICATION_JSON)
                        .content(loginBody("nobody@example.com", "demo-password")))
                .andExpect(status().isUnauthorized())
                .andReturn()
                .getResponse()
                .getContentAsString();

        assertThat(wrongPassword).isNotBlank().isEqualTo(unknownEmail);
        assertThat(wrongPassword).doesNotContain("ana@example.com", "nobody@example.com");
    }

    @Test
    void login_blankFields_return400() throws Exception {
        for (String body : new String[] {
            loginBody("", "demo-password"), loginBody("ana@example.com", ""), loginBody("  ", "  "), "{}"
        }) {
            mockMvc.perform(post("/auth/login")
                            .contentType(MediaType.APPLICATION_JSON)
                            .content(body))
                    .andExpect(status().isBadRequest());
        }
    }

    @Test
    void seededPasswordsAreStoredAsArgon2id() {
        var hashes = jdbc.queryForList("SELECT password_hash FROM wallet_db.users", String.class);
        assertThat(hashes).hasSize(3).allSatisfy(h -> assertThat(h).startsWith("$argon2id$"));
        assertThat(hashes).noneMatch(h -> h.contains("demo-password"));
    }

    @Test
    void seederRunTwice_createsEachUserOnce() throws Exception {
        seeder.run(null);
        seeder.run(null);

        assertThat(jdbc.queryForObject("SELECT count(*) FROM wallet_db.users", Integer.class))
                .isEqualTo(3);
        assertThat(jdbc.queryForObject(
                        "SELECT role FROM wallet_db.users WHERE email = 'admin@example.com'", String.class))
                .isEqualTo("admin");
    }
}
