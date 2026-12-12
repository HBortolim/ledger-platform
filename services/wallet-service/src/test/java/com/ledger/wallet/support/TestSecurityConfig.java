package com.ledger.wallet.support;

import java.security.interfaces.RSAPrivateKey;
import java.security.interfaces.RSAPublicKey;
import org.springframework.boot.test.context.TestConfiguration;
import org.springframework.context.annotation.Bean;
import org.springframework.context.annotation.Primary;

@TestConfiguration
public class TestSecurityConfig {

    @Bean
    @Primary
    public RSAPublicKey jwtPublicKey() {
        return JwtTestHelper.publicKey();
    }

    @Bean
    @Primary
    public RSAPrivateKey jwtPrivateKey() {
        return (RSAPrivateKey) JwtTestHelper.KEY_PAIR.getPrivate();
    }
}
