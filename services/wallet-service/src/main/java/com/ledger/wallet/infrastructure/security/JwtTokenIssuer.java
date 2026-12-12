package com.ledger.wallet.infrastructure.security;

import com.ledger.wallet.application.usecase.TokenIssuer;
import io.jsonwebtoken.Jwts;
import java.security.interfaces.RSAPrivateKey;
import java.time.Duration;
import java.time.Instant;
import java.util.Date;
import java.util.UUID;
import org.springframework.stereotype.Component;

/** Signs RS256 tokens that {@link JwtTokenParser} verifies with the matching public key. */
@Component
public class JwtTokenIssuer implements TokenIssuer {

    private static final Duration LIFETIME = Duration.ofHours(1);

    private final RSAPrivateKey privateKey;

    public JwtTokenIssuer(RSAPrivateKey jwtPrivateKey) {
        this.privateKey = jwtPrivateKey;
    }

    @Override
    public String issue(UUID userId, String role) {
        Instant now = Instant.now();
        return Jwts.builder()
                .subject(userId.toString())
                .claim("role", role)
                .issuedAt(Date.from(now))
                .expiration(Date.from(now.plus(LIFETIME)))
                .signWith(privateKey, Jwts.SIG.RS256)
                .compact();
    }

    @Override
    public long lifetimeSeconds() {
        return LIFETIME.toSeconds();
    }
}
