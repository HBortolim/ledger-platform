package com.ledger.wallet.application.usecase;

import static org.assertj.core.api.Assertions.assertThat;
import static org.assertj.core.api.Assertions.assertThatThrownBy;

import com.ledger.wallet.domain.exception.InvalidCredentialsException;
import com.ledger.wallet.domain.model.User;
import java.util.ArrayList;
import java.util.List;
import java.util.Optional;
import java.util.UUID;
import org.junit.jupiter.api.Test;
import org.springframework.security.crypto.password.PasswordEncoder;

class LoginUseCaseTest {

    /** Hashes are "hash:" + password, and every match is recorded. */
    private static final class RecordingEncoder implements PasswordEncoder {
        final List<String> checkedAgainst = new ArrayList<>();

        @Override
        public String encode(CharSequence raw) {
            return "hash:" + raw;
        }

        @Override
        public boolean matches(CharSequence raw, String encoded) {
            checkedAgainst.add(encoded);
            return encoded.equals("hash:" + raw);
        }
    }

    private final RecordingEncoder encoder = new RecordingEncoder();
    private final UUID userId = UUID.randomUUID();
    private final List<String> lookups = new ArrayList<>();

    private final UserRepository users = new UserRepository() {
        @Override
        public Optional<User> findByEmail(String email) {
            lookups.add(email);
            return email.equals("ana@example.com")
                    ? Optional.of(new User(userId, email, "hash:secret", "user"))
                    : Optional.empty();
        }

        @Override
        public void insertIfAbsent(User user) {}
    };

    private final TokenIssuer tokens = new TokenIssuer() {
        @Override
        public String issue(UUID id, String role) {
            return "token-for-" + id + "-" + role;
        }

        @Override
        public long lifetimeSeconds() {
            return 3600;
        }
    };

    private final LoginUseCase useCase = new LoginUseCase(users, encoder, tokens);

    @Test
    void execute_normalizesTheEmailBeforeTheLookup() {
        var result = useCase.execute("  ANA@Example.com ", "secret");

        assertThat(lookups).containsExactly("ana@example.com");
        assertThat(result.token()).isEqualTo("token-for-" + userId + "-user");
        assertThat(result.expiresInSeconds()).isEqualTo(3600);
    }

    @Test
    void execute_unknownEmail_stillChecksAHashSoTimingDoesNotRevealIt() {
        encoder.checkedAgainst.clear();

        assertThatThrownBy(() -> useCase.execute("nobody@example.com", "secret"))
                .isInstanceOf(InvalidCredentialsException.class);

        assertThat(encoder.checkedAgainst).hasSize(1);
    }

    @Test
    void execute_wrongPassword_isRejected() {
        assertThatThrownBy(() -> useCase.execute("ana@example.com", "wrong"))
                .isInstanceOf(InvalidCredentialsException.class);
    }
}
