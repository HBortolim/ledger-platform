package com.ledger.wallet.application.usecase;

import com.ledger.wallet.domain.exception.InvalidCredentialsException;
import com.ledger.wallet.domain.model.User;
import java.util.Locale;
import java.util.UUID;
import org.slf4j.Logger;
import org.slf4j.LoggerFactory;
import org.springframework.security.crypto.password.PasswordEncoder;
import org.springframework.stereotype.Service;

@Service
public class LoginUseCase {

    private static final Logger LOGGER = LoggerFactory.getLogger(LoginUseCase.class);

    public record Result(String token, long expiresInSeconds) {}

    private final UserRepository users;
    private final PasswordEncoder encoder;
    private final TokenIssuer tokens;
    // Checked for an unknown email, so a miss costs as much as a wrong password.
    private final String dummyHash;

    public LoginUseCase(UserRepository users, PasswordEncoder encoder, TokenIssuer tokens) {
        this.users = users;
        this.encoder = encoder;
        this.tokens = tokens;
        this.dummyHash = encoder.encode(UUID.randomUUID().toString());
    }

    public Result execute(String email, String password) {
        User user = users.findByEmail(normalize(email)).orElse(null);
        // Neither the email nor the password is logged: both are credentials.
        boolean matches = encoder.matches(password, user != null ? user.passwordHash() : dummyHash);
        if (user == null || !matches) {
            LOGGER.info("Login rejected");
            throw new InvalidCredentialsException();
        }
        LOGGER.info("Login accepted for user: {}", user.id());
        return new Result(tokens.issue(user.id(), user.role()), tokens.lifetimeSeconds());
    }

    public static String normalize(String email) {
        return email.strip().toLowerCase(Locale.ROOT);
    }
}
