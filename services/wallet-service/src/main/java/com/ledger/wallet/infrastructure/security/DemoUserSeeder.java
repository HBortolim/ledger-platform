package com.ledger.wallet.infrastructure.security;

import com.ledger.wallet.application.usecase.UserRepository;
import com.ledger.wallet.domain.model.User;
import java.util.List;
import java.util.UUID;
import org.slf4j.Logger;
import org.slf4j.LoggerFactory;
import org.springframework.beans.factory.annotation.Value;
import org.springframework.boot.ApplicationArguments;
import org.springframework.boot.ApplicationRunner;
import org.springframework.security.crypto.password.PasswordEncoder;
import org.springframework.stereotype.Component;

/** Creates the demo users at start-up. An empty {@code auth.demo-password} seeds nothing. */
@Component
public class DemoUserSeeder implements ApplicationRunner {

    private static final Logger LOGGER = LoggerFactory.getLogger(DemoUserSeeder.class);

    private record Demo(String id, String email, String role) {}

    private static final List<Demo> USERS = List.of(
            new Demo("10000000-0000-0000-0000-000000000001", "ana@example.com", "user"),
            new Demo("10000000-0000-0000-0000-000000000002", "bruno@example.com", "user"),
            new Demo("10000000-0000-0000-0000-000000000003", "admin@example.com", "admin"));

    private final UserRepository users;
    private final PasswordEncoder encoder;
    private final String demoPassword;

    public DemoUserSeeder(
            UserRepository users, PasswordEncoder encoder, @Value("${auth.demo-password:}") String demoPassword) {
        this.users = users;
        this.encoder = encoder;
        this.demoPassword = demoPassword;
    }

    @Override
    public void run(ApplicationArguments args) {
        if (demoPassword.isBlank()) {
            return;
        }
        for (Demo demo : USERS) {
            // Skip the hash for a user that exists: Argon2 is slow on purpose.
            if (users.findByEmail(demo.email()).isEmpty()) {
                users.insertIfAbsent(
                        new User(UUID.fromString(demo.id()), demo.email(), encoder.encode(demoPassword), demo.role()));
            }
        }
        LOGGER.info("Demo users ensured: {}", USERS.size());
    }
}
