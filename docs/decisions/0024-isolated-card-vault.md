# ADR-0024: Card numbers live in an isolated vault, and the CVV is derived

**Status:** Accepted
**Date:** 2026-12-27

## Context

The platform is the card issuer (ADR-0020), so it creates card numbers and must be able to show one to
its owner and recognise it at checkout. The more systems that can see a number, the more systems a leak
could come from, and the more of the platform a security review would have to cover. This project is
*designed around PCI-DSS scope reduction*: keep card data in as few places as possible. It is not, and
never claims to be, PCI-DSS compliant, which needs an outside assessment.

## Decision

**A separate service, the Card Vault, is the only place a card number exists.**

- **Own schema and database role.** Tables are in `vault_db`, owned by migrations in
  `services/card-vault/migrations` (ADR-0004). The service runs as `vault_app`, which can `SELECT` and
  `INSERT` on `vault_db.cards` and has no privilege on any other schema. No other service role can read
  `vault_db`. A test (`TestRoleIsolation`) checks both directions against the other services' real
  migrations.
- **Encrypted at rest.** The number is encrypted with AES-256-GCM. A fresh random nonce is used for each
  encryption, and the card id is bound as additional authenticated data, so a ciphertext copied onto
  another row fails to decrypt.
- **Found by a keyed hash.** Encryption is randomized, so the number cannot be searched in ciphertext. A
  second column holds `HMAC-SHA256(index key, number)`, unique, used to look a card up when its number is
  typed at checkout (a blind index).
- **The CVV is never stored.** It is derived: the first four bytes of
  `HMAC-SHA256(cvv key, number|MM|YYYY)` as a number, modulo 1000, zero-padded to three digits. To verify,
  recompute and compare in constant time. A copy of the database holds no CVVs.
- **Three different keys** (encryption, index, CVV), from environment variables. The service refuses to
  start if one is missing, is not 32 bytes, or repeats another. Each row records a `key_version` so a
  later rotation has somewhere to start; rotation itself is not built.
- **Numbers are fake by construction.** Fixed prefix `999999`, valid Luhn digit. The vault never accepts
  any other prefix.
- **Only two routes are meant for browsers** (reveal, tokenize). Issuing and redeeming are internal, and
  need the `X-Service-Token` header, a shared secret (`VAULT_SERVICE_TOKEN`, at least 32 characters) compared
  in constant time. Without it, anyone who reached the port could claim a user's one card slot.
  Reveal answers only the card's owner, only for the `user` role, and with `Cache-Control: no-store`.
- **Nothing sensitive is logged.** The request logger records the method, the route template and the
  status. It never records a body, a query or a header. A test searches the log for the number, the CVV
  and the token.

## Rejected

- **Card data in the Wallet Service.** Simplest, but every endpoint, log line, trace and backup of the
  Wallet Service would then be able to hold a number, and the idempotency table already stores response
  bodies.
- **Storing the CVV.** Nothing needs it stored; deriving it costs one HMAC.
- **Encrypting inside the Wallet Service and storing the ciphertext there.** Keeps the key and the data in
  one blast radius.

## Consequences

- Creating a card and paying with it now cross a service boundary (Tasks 4 and 6 of phase 2).
- Everything else sees only the card id, the last four digits and the expiry.

## What this does not protect against

- Someone who holds the running vault process or all three keys can read every number. There is no HSM
  or external key manager.
- The three keys are plain environment variables. The values committed in `docker-compose.yml` are for
  local development only.
- The service token is one shared secret in an environment variable, not mutual TLS: it proves the caller
  knows the secret, not which machine it is. The Ledger Service has no such check; adding one is a separate
  decision.
- The database role passwords in the migrations (`vault_app`, like `ledger_app` before it) are development
  defaults. A deployed environment must set its own with `ALTER ROLE` from a secret (phase 6).
