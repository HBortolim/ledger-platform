# ADR-0023: Password login in the Wallet Service

**Status:** Accepted
**Date:** 2026-12-20

## Context

Until phase 1 the only way to get a token was `scripts/generate-jwt.sh`, which signs with the
private key on the developer's machine. A card product needs a user to log in. The Wallet Service
already verifies RS256 tokens, so it is the natural place to issue them.

## Decision

**`POST /auth/login` takes an email and a password and returns an RS256 JWT with the same claims
(`sub`, `role`) as every other token.**

- Passwords are hashed with Argon2id (`Argon2PasswordEncoder.defaultsForSpringSecurity_v5_8()`,
  with BouncyCastle). There is no signup: users are seeded at startup (`DemoUserSeeder`) with the
  password in `DEMO_PASSWORD`.
- The email is trimmed and lowercased. An unknown email and a wrong password get the **same** `401
  INVALID_CREDENTIALS`, and the unknown-email path verifies against a dummy hash so the two take
  the same time.
- Neither the email nor the password is logged, and `LoginRequest.toString()` hides both.
- The service now needs the **private** key (`jwt.private-key-path`); compose mounts it read-only.
  `scripts/generate-jwt.sh` stays for tests and ops.

## Rejected

- **Keycloak or another identity provider.** It would add a service, a database and a realm
  configuration to a platform whose point is the ledger, to solve a login screen.

## Consequences

- The Wallet Service holds a signing key. `keys/private.pem` is git-ignored and mounted into the
  container, never baked into an image.
- Roles are a column on the user (`user`, `admin`); the `agent` role is not issued yet.
- Moving to an external provider later means replacing the issuer behind `TokenIssuer`, not the
  verifier.
