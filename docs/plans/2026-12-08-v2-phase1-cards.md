# v2 Phase 1: Login and Card Operations Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** A user logs in and holds a credit card; a merchant can authorize, capture, void and refund against it, safely under concurrency.

**Architecture:** The Ledger Service gains typed accounts with a minimum balance, and a `holds` table, all guarded by the existing per-account row lock (ADR-0002). The Wallet Service gains password login, cards, merchants and admin-only "merchant simulator" endpoints. The Projection Service does not change.

**Tech Stack:** Go (pgx, gin, dockertest), Java 26 / Spring Boot (Testcontainers, WireMock, jjwt, Argon2 via spring-security-crypto and `org.bouncycastle:bcprov-jdk18on`), Postgres 19.

**Spec:** [`docs/SPEC-v2.md`](../SPEC-v2.md) §4, §5, §10. **Needs phase 0 merged.**

**Not in this phase:** card numbers and vault, products and checkout, statements, bill payment, mandates, agent.

## Global Constraints

- Currency is USD. Money is `NUMERIC(19,2)`, `BigDecimal` or `domain.Money`; never floating point. On the wire, a string or number with exactly 2 decimals.
- `available = balance - minimum - active holds`. Minimum: wallet `0`, card `-limit`, merchant `0`, system funding none.
- Default card limit `5000.00`. Default hold lifetime `168h`. One capture per hold.
- A hold is active only while `status = 'ACTIVE' AND expires_at > clock_timestamp()`, evaluated **after** the card row is locked. (`now()` is the transaction's start time and would be wrong after waiting on a lock.)
- Accounts are always locked in sorted id order (`sortedAccountIDs`), as postings do.
- `ledger_entries` stays append-only. `ledger_app` gets no `DELETE` on `holds`.
- SQL is parameterized. Emails and passwords are never logged.
- Applied migrations are never edited; every Go `up` has a `down`.
- Run Go commands with `GOWORK=off`. No `Co-Authored-By` trailer. Do not commit `keys/public.pem`.
- Branch: `v2/phase-1`.

## Review Focus

- A hold that expires while a capture waits for the lock must not be captured (Task 3).
- Retrying a capture or refund that already succeeded returns the original, not "hold not active" or "exceeds capture" (Tasks 3, 4).
- Reusing a hold id or idempotency key with a different amount or card is a conflict, never a silent success (Task 2).
- A card account must not be reachable through `POST /ledger/postings` (Task 1).
- An email typed with capitals or surrounding spaces still logs in; unknown email and wrong password are indistinguishable (Task 6).

## Ledger HTTP contract (used by Tasks 1–4, 7, 8)

| Route | Body | Success |
|---|---|---|
| `POST /ledger/accounts` | `accountId`, `type` (`CARD`\|`MERCHANT`), `creditLimit` (CARD only) | `201`; `200` if identical already exists |
| `GET /ledger/accounts/{id}` | | `200` `accountId,type,balance,minimumBalance,held,available` |
| `POST /ledger/holds` | `holdId,cardAccountId,merchantAccountId,amount` | `201` hold; `200` identical replay |
| `GET /ledger/holds/{id}` | | `200` hold |
| `POST /ledger/holds/{id}/capture` | `transactionId,amount` | `201` posting; `200` replay |
| `POST /ledger/holds/{id}/void` | | `200` hold (also if already voided) |
| `POST /ledger/refunds` | `transactionId,captureTransactionId,amount` | `201` posting; `200` replay |

A hold is `holdId,cardAccountId,merchantAccountId,amount,capturedAmount,status,expiresAt`, where `status` is `ACTIVE|CAPTURED|VOIDED|EXPIRED` (`EXPIRED` is derived, never stored).

Errors are `{code,message}`: `404` `ACCOUNT_NOT_FOUND`, `HOLD_NOT_FOUND`; `409` `ACCOUNT_CONFLICT`, `HOLD_CONFLICT`; `422` `INSUFFICIENT_CREDIT`, `DAILY_LIMIT_EXCEEDED`, `HOLD_NOT_ACTIVE`, `HOLD_EXPIRED`, `CAPTURE_EXCEEDS_HOLD`, `NOT_A_CAPTURE`, `REFUND_EXCEEDS_CAPTURE`, `INSUFFICIENT_FUNDS`, `CARD_ACCOUNT_NOT_POSTABLE`; `503` `DB_UNAVAILABLE`.

---

### Task 1: Typed accounts with a minimum balance

**Files** (under `services/ledger-service/`):
- Create: `migrations/0007_account_policies.{up,down}.sql`, `internal/domain/account.go`, `internal/repository/accounts.go`, `internal/service/card.go`, `internal/handler/card.go`, `tests/account_test.go`
- Modify: `internal/repository/posting.go`, `internal/domain/errors.go`, `internal/handler/{routes,posting}.go`, `cmd/server/main.go`, `docs/decisions/0008-system-account-may-overdraw.md` (dated amendment)

**Interfaces — Produces:**
```go
type AccountType string // AccountWallet="WALLET", AccountCard="CARD", AccountMerchant="MERCHANT", AccountSystem="SYSTEM"
type Account struct { ID uuid.UUID; Type AccountType; Balance decimal.Decimal; MinBalance *decimal.Decimal; Held decimal.Decimal }
func (a Account) CanDebit(amount decimal.Decimal) bool // nil MinBalance: always true

func (r *PostingRepository) CreateAccount(ctx, id uuid.UUID, t domain.AccountType, min decimal.Decimal) (created bool, err error)
func (r *PostingRepository) GetAccount(ctx, id uuid.UUID) (domain.Account, error)
func (r *PostingRepository) EnsureSystemAccount(ctx) error // called at startup for r.systemAccountID
// unexported, used by Tasks 2-4:
func lockAccounts(ctx, tx pgx.Tx, ids []uuid.UUID) (map[uuid.UUID]lockedAccount, error) // balance, entrySeq, type, minBalance
func writePosting(ctx, tx pgx.Tx, t domain.LedgerTransaction, locked map[uuid.UUID]lockedAccount) error // seqs, header, entries, balances, outbox
```
`service.NewCardService(repo)` and `handler.NewCardHandler(svc)` are the home of all card routes.

Migration: add `account_type VARCHAR(16) NOT NULL DEFAULT 'WALLET'` (check the four values) and `min_balance NUMERIC(19,2) DEFAULT 0` (nullable) to `account_balances_locked`; set `SYSTEM`/`NULL` on `00000000-0000-0000-0000-000000000001`.

- [ ] **Step 1: Write failing tests** in `tests/account_test.go`:
  - `TestCreateAccountIsIdempotent`: card with limit `5000.00` → created; same again → not created, no error; limit `100.00` → `ErrAccountConflict`.
  - `TestGetCardAccount`: new card → balance `0`, minimum `-5000.00`, available `5000.00`.
  - `TestCreateAccountOnExistingWalletRowConflicts`: id already used by a posting → `ErrAccountConflict`.
  - `TestPostingRejectsCardAccount`: a transfer debiting, and one crediting, a card → `422 CARD_ACCOUNT_NOT_POSTABLE`, no rows written.
  - `TestSystemAccountStillOverdraws` and `TestWalletStillCannotOverdraw`: v1 behaviour unchanged.
- [ ] **Step 2:** `GOWORK=off go test ./tests -run 'Account|SystemAccount|WalletStill|CardAccount' -v`. Expected: FAIL (undefined).
- [ ] **Step 3:** Implement. `checkAvailableBalance` now uses the locked `minBalance` in place of the `systemAccountID` special case. The daily cap keeps its system exemption. `Post` rejects CARD accounts, then calls `writePosting`. A `creditLimit` follows `domain.NewMoney` rules.
- [ ] **Step 4:** `GOWORK=off go test ./...`. Expected: PASS, including all v1 concurrency and rollback tests.
- [ ] **Step 5:** Commit `feat(ledger): typed accounts with a minimum balance`.

### Task 2: Authorize and void

**Files:**
- Create: `migrations/0008_holds.{up,down}.sql`, `internal/domain/hold.go`, `internal/repository/holds.go`, `tests/hold_test.go`
- Modify: `internal/repository/posting.go`, `internal/service/card.go`, `internal/handler/{card,routes}.go`, `internal/config/config.go` (`HOLD_TTL`, default `168h`, must be positive), `cmd/server/main.go`

**Interfaces — Produces:**
```go
type HoldStatus string // ACTIVE, CAPTURED, VOIDED (+ HoldExpired for display)
type Hold struct { ID, CardAccountID, MerchantAccountID uuid.UUID; Amount Money; CapturedAmount decimal.Decimal; Status HoldStatus; CapturedTransactionID *uuid.UUID; ExpiresAt, CreatedAt time.Time }

func (r *PostingRepository) Authorize(ctx, h domain.Hold, ttl time.Duration) (hold domain.Hold, created bool, err error)
func (r *PostingRepository) Void(ctx, holdID uuid.UUID) (domain.Hold, error)
func (r *PostingRepository) GetHold(ctx, holdID uuid.UUID) (domain.Hold, error)
func activeHeld(ctx, tx pgx.Tx, accountID uuid.UUID) (decimal.Decimal, error)
```
Table `ledger_db.holds`: the fields above; `captured_amount` default 0; `captured_transaction_id` UNIQUE, FK to `ledger_transactions`; index `(card_account_id) WHERE status='ACTIVE'`; grant `SELECT, INSERT, UPDATE` to `ledger_app` and `SELECT` to nobody else.

- [ ] **Step 1: Write failing tests** (limit `100.00` unless said):
  - `TestAuthorizeReducesAvailable`: hold `60.00` → balance `0`, held `60.00`, available `40.00`; no ledger entry, no outbox row.
  - `TestAuthorizeBeyondLimit`: `100.01` → `INSUFFICIENT_CREDIT`.
  - `TestAuthorizeReplayAndConflict`: same id and fields → `created=false`; same id, other amount or card → `ErrHoldConflict`; held counts it once.
  - `TestConcurrentAuthorizationsNeverExceedLimit` (TST-CARD-1): 50 goroutines of `10.00` → exactly 10 succeed, the rest `INSUFFICIENT_CREDIT`; use `newHighConcurrencyPool`.
  - `TestExpiredHoldFreesCredit` (TST-CARD-4): ttl `50ms`, sleep, then authorize `100.00` succeeds; `GetHold` reports `EXPIRED`.
  - `TestVoid`: frees credit; voiding twice succeeds; voiding an expired hold succeeds; unknown id → `HOLD_NOT_FOUND`.
  - `TestAuthorizeDailyCap`: repository with cap `50.00`: `30.00` then `30.00` → `DAILY_LIMIT_EXCEEDED`.
  - `TestAuthorizeUnknownAccounts`: card or merchant missing or of the wrong type → `ACCOUNT_NOT_FOUND`.
  - Extend `assertLedgerSchemaHealthy`: `DELETE` on `holds` is denied.
- [ ] **Step 2:** `GOWORK=off go test ./tests -run 'Authorize|Hold|Void' -v`. Expected: FAIL.
- [ ] **Step 3:** Implement. Order inside the transaction: lock card and merchant → look up hold id (replay or conflict) → check types → available credit → daily cap (today's card debits + today's active holds + amount) → insert with `expires_at = clock_timestamp() + ttl`. `Void` reads the card id, locks it, then re-reads the hold. `GetAccount` and `checkAvailableBalance` subtract `activeHeld` for CARD accounts. Add metric `ledger_holds_total{operation,status}`.
- [ ] **Step 4:** `GOWORK=off go test ./...`. Expected: PASS.
- [ ] **Step 5:** Commit `feat(ledger): authorization holds`.

### Task 3: Capture

**Files:** Create `tests/capture_test.go`; modify `internal/domain/{ledger,errors}.go`, `internal/repository/holds.go`, `internal/service/card.go`, `internal/handler/{card,routes}.go`

**Interfaces:**
- Consumes: `lockAccounts`, `writePosting`, `GetHold`.
- Produces: `TransactionCardCapture TransactionType = "CARD_CAPTURE"`; `func (r *PostingRepository) Capture(ctx, holdID, txID uuid.UUID, amount domain.Money) (created bool, err error)`.

- [ ] **Step 1: Write failing tests:**
  - `TestCapturePartial`: hold `60.00`, capture `45.00` → card `-45.00`, merchant `45.00`, held `0`, hold `CAPTURED` with `capturedAmount 45.00`, one outbox row of type `CARD_CAPTURE`.
  - `TestCaptureReplay` (TST-CARD-3): same `transactionId` twice → `created=false`, one transaction. Same id with another amount → `ErrHoldConflict`.
  - `TestCaptureTwiceWithNewID` → `HOLD_NOT_ACTIVE`; `TestCaptureTooMuch` (`60.01`) → `CAPTURE_EXCEEDS_HOLD`.
  - `TestCaptureExpired` → `HOLD_EXPIRED`.
  - `TestCaptureExpiringWhileWaitingForLock`: ttl `300ms`; a second connection holds `FOR UPDATE` on the card row; start the capture; release after `600ms` → `HOLD_EXPIRED`.
  - `TestCaptureVoidRace` (TST-CARD-2): 20 iterations; exactly one of the two succeeds and balances match the winner.
  - `TestCaptureIgnoresDailyCap`: authorize under a cap, then capture through a repository with a lower cap → succeeds.
- [ ] **Step 2:** `GOWORK=off go test ./tests -run Capture -v`. Expected: FAIL.
- [ ] **Step 3:** Implement: lock card and merchant → if `txID` exists, verify it is this hold's capture → check status, expiry, amount → `writePosting` (debit card, credit merchant) → mark hold. No limit or cap check.
- [ ] **Step 4:** `GOWORK=off go test ./...`. Expected: PASS.
- [ ] **Step 5:** Commit `feat(ledger): capture holds`.

### Task 4: Refund

**Files:** Create `tests/refund_test.go`; modify the same ledger files as Task 3.

**Interfaces — Produces:** `TransactionCardRefund = "CARD_REFUND"`; `func (r *PostingRepository) Refund(ctx, txID, captureTxID uuid.UUID, amount domain.Money) (created bool, err error)`.

- [ ] **Step 1: Write failing tests** (capture of `45.00`):
  - `TestRefundPartialThenRest`: `20.00` then `25.00` → card `0`, merchant `0`; both link `reverses_transaction_id` to the capture.
  - `TestRefundBeyondCapture`: a further `0.01` → `REFUND_EXCEEDS_CAPTURE`.
  - `TestRefundReplay`: same id after a full refund → `created=false`.
  - `TestRefundOfNonCapture`: a transfer id or unknown id → `NOT_A_CAPTURE`.
  - `TestConcurrentRefundsNeverExceedCapture`: 10 goroutines of `10.00` → exactly 4 succeed.
- [ ] **Step 2:** `GOWORK=off go test ./tests -run Refund -v`. Expected: FAIL.
- [ ] **Step 3:** Implement: read the capture's two accounts → lock → replay check → sum earlier refunds → merchant `CanDebit` → `writePosting` (debit merchant, credit card).
- [ ] **Step 4:** `GOWORK=off go test ./...`, then in `services/projection-service` run `GOWORK=off go test ./...`. Expected: PASS.
- [ ] **Step 5:** Commit `feat(ledger): refunds`.

### Task 5: Reconciliation checks

**Files:** Modify `internal/domain/reconciliation.go`, `internal/repository/reconciliation.go`, `internal/service/reconciliation.go`, `internal/handler/reconciliation.go`, `tests/reconciliation_repository_test.go`

**Interfaces — Produces:** `ReconciliationReport` gains `BelowMinimum` and `CaptureMismatch`, each `{Total int; Sample []…}` with `Clean()` and `Truncated()`, included in `ReconciliationReport.Clean()` and in the JSON as `belowMinimum`, `captureMismatch`.
```go
func (r *ReconciliationRepository) BelowMinimum(ctx, limit int) (domain.BelowMinimumFindings, error)
func (r *ReconciliationRepository) CaptureMismatches(ctx, limit int) (domain.CaptureFindings, error)
```
- [ ] **Step 1: Write failing tests.** Corrupt with the owner DSN: a balance below its minimum; a `CAPTURED` hold whose `captured_amount` differs from the entry; a `CARD_CAPTURE` with no hold. Each is reported; a clean database after authorize, capture, refund reports `Clean()`.
- [ ] **Step 2:** `GOWORK=off go test ./tests -run Reconciliation -v`. Expected: FAIL.
- [ ] **Step 3:** Implement both queries and wire them into the pass and its findings metrics.
- [ ] **Step 4:** `GOWORK=off go test ./...`. Expected: PASS.
- [ ] **Step 5:** Commit `feat(ledger): reconcile minimum balances and captures`.

### Task 6: Password login

**Files** (under `services/wallet-service/`, Java root `src/main/java/com/ledger/wallet/`):
- Create: `db/migration/V5__users.sql`, `domain/model/User.java`, `application/usecase/{UserRepository,TokenIssuer,LoginUseCase}.java`, `infrastructure/persistence/UserJdbcRepository.java`, `infrastructure/security/{JwtTokenIssuer,DemoUserSeeder}.java`, `api/controller/AuthController.java`, `api/dto/{LoginRequest,LoginResponse}.java`, test `api/controller/AuthControllerIT.java`
- Modify: `pom.xml`, `JwtProperties.java`, `SecurityConfig.java`, `JwtAuthFilter.java` (`/auth/login` public), `application.yml`, `src/test/.../support/TestSecurityConfig.java` (private key bean), `docker-compose.yml`

**Interfaces — Produces:**
- `record User(UUID id, String email, String passwordHash, String role)`
- `interface TokenIssuer { String issue(UUID userId, String role); }` — RS256, claims `sub, role, iat, exp`, lifetime 1 hour
- `POST /auth/login {email,password}` → `200 {token, expiresInSeconds: 3600}` or `401`
- Config `jwt.private-key-path` (`JWT_PRIVATE_KEY_PATH`), `auth.demo-password` (`DEMO_PASSWORD`, empty = seed nothing)
- Seeded: `ana@example.com` = `10000000-0000-0000-0000-000000000001` (user), `bruno@example.com` = `…0002` (user), `admin@example.com` = `…0003` (admin)

- [ ] **Step 1: Write failing tests:** correct password → token accepted by `POST /wallets`; admin token passes an `/admin/**` route; `"  ANA@Example.com "` logs in; wrong password and unknown email give identical `401` bodies; blank fields → `400`; stored hash starts with `$argon2id$`; seeder run twice creates three users once.
- [ ] **Step 2:** `./mvnw -q verify`. Expected: FAIL.
- [ ] **Step 3:** Implement with `Argon2PasswordEncoder.defaultsForSpringSecurity_v5_8()`. Normalize email with `strip().toLowerCase(Locale.ROOT)`. For an unknown email, verify against a dummy hash so timing does not reveal it. Compose sets `JWT_PRIVATE_KEY_PATH=/keys/private.pem`, `DEMO_PASSWORD=demo-password`.
- [ ] **Step 4:** `./mvnw -q spotless:apply && ./mvnw -q verify`. Expected: PASS. Check `make up`, log in with `curl`, `make down`.
- [ ] **Step 5:** Commit `feat(wallet): password login`.

### Task 7: Cards, merchants and one idempotent-call helper

**Files:**
- Create: `db/migration/V6__cards_merchants.sql`, `domain/model/{Card,Merchant}.java`, `application/usecase/{CardRepository,MerchantRepository,CreateCardUseCase,GetCardUseCase,CardLedger}.java`, `application/idempotency/IdempotentExecutor.java`, `infrastructure/persistence/{Card,Merchant}JdbcRepository.java`, `infrastructure/ledger/CardLedgerClient.java`, `infrastructure/ledger/MerchantAccountsInitializer.java`, `api/controller/CardController.java`, tests `CardControllerIT`, `IdempotentExecutorTest`
- Modify: `CreateTransferUseCase.java`, `ExternalMovementUseCase.java` (use the helper)

**Interfaces — Produces:**
```java
// port in application/usecase, implemented by CardLedgerClient; unavailable -> LedgerUnavailableException
interface CardLedger {
  void ensureAccount(UUID accountId, String type, BigDecimal creditLimit);
  AccountView account(UUID accountId);                       // balance, minimumBalance, held, available
  LedgerReply authorize(UUID holdId, UUID cardId, UUID merchantId, BigDecimal amount);
  LedgerReply capture(UUID holdId, UUID transactionId, BigDecimal amount);
  LedgerReply voidHold(UUID holdId);
  LedgerReply refund(UUID transactionId, UUID captureTransactionId, BigDecimal amount);
  Optional<HoldView> hold(UUID holdId);
}
sealed interface LedgerReply { record Ok(Instant at) …; record Rejected(int status, String code, String message) … }

// application/idempotency
TransferOutcome execute(UUID userId, String key, String fingerprint,
    Function<UUID, TransferOutcome> call, Function<UUID, Optional<TransferOutcome>> recover);
```
- `POST /cards` → `201 {cardId, creditLimit}`; the user's existing card → `200`. One card per user (`owner_id UNIQUE`). Card id = ledger account id.
- `GET /cards/{cardId}` → `{cardId, currency, creditLimit, owed, held, available}`, owner only, else `403`. `owed = max(0, -balance)`.
- `GET /merchants` → `[{merchantId, name, category}]`. Seeded: `Volt Electronics` (ELECTRONICS), `Page Turner` (BOOKS), `Green Basket` (GROCERIES), fixed ids `20000000-0000-0000-0000-00000000000{1,2,3}`.

- [ ] **Step 1: Write failing tests** (WireMock for the ledger, as `TransferControllerIT`): create → `201` and `creditLimit "5000.00"` sent to the ledger; second create → `200`, same id; ledger down → `503` with `Retry-After`, and a retry then succeeds; `owed` is `45.00` for balance `-45.00` and `0.00` for `+5.00`; another user → `403`; a card id as transfer source or destination is refused (`403` / `WALLET_NOT_ACTIVE`).
  `IdempotentExecutorTest`: new, replay, mismatch (`IDEMPOTENCY_KEY_MISMATCH`), in-progress recovered, ledger unavailable marks the key failed.
- [ ] **Step 2:** `./mvnw -q verify`. Expected: FAIL.
- [ ] **Step 3:** Implement. The helper is the `switch` now duplicated in the two use cases. Insert the card row, then `ensureAccount`; both repeatable. `MerchantAccountsInitializer` ensures merchant accounts lazily before the first authorization rather than at startup, so the app starts without the ledger.
- [ ] **Step 4:** `./mvnw -q verify`. Expected: PASS, with existing transfer and movement tests unchanged. `ArchitectureTest` passes without adding to the frozen store.
- [ ] **Step 5:** Commit `feat(wallet): cards and merchants`.

### Task 8: Merchant simulator endpoints

Admin-only stand-ins for the merchant. Phase 2's checkout will call the same use case with a catalog price. They live under `/admin`, which the public proxy will not route.

**Files:** Create `application/usecase/CardPaymentUseCase.java`, `api/controller/CardPaymentController.java`, `api/dto/{AuthorizeRequest,AmountRequest}.java`, test `CardPaymentControllerIT`; modify `RequestFingerprint.java`, `GlobalExceptionHandler.java` (amount errors → `422 INVALID_AMOUNT`), `DomainErrorCode.java`

**Interfaces — Consumes:** `CardLedger`, `IdempotentExecutor`. **Produces:**

| Route | Body | `201` body |
|---|---|---|
| `POST /admin/card-authorizations` | `cardId, merchantId, amount` | `{authorizationId, status:"AUTHORIZED", at}` |
| `POST /admin/card-authorizations/{id}/capture` | `amount` | `{transactionId, status:"CAPTURED", at}` |
| `POST /admin/card-authorizations/{id}/void` | | `200 {authorizationId, status:"VOIDED"}` |
| `POST /admin/card-captures/{transactionId}/refunds` | `amount` | `{transactionId, status:"REFUNDED", at}` |

All four require `Idempotency-Key` (`400` without). `authorizationId` and `transactionId` are the ADR-0006 derivation.

- [ ] **Step 1: Write failing tests:** each happy path; missing key → `400`; user token → `403`; replay is byte-identical and the ledger is called once; same key, different amount → `422 IDEMPOTENCY_KEY_MISMATCH`; ledger rejection passes its status and code through; ledger down → `503`; stuck `PENDING` key recovers from `hold(id)` (authorize) or `getTransaction(id)` (capture, refund). Fingerprints include an operation `type` and the path id.
- [ ] **Step 2:** `./mvnw -q verify`. Expected: FAIL.
- [ ] **Step 3:** Implement. Unknown card or merchant → `422` before calling the ledger.
- [ ] **Step 4:** `./mvnw -q spotless:apply && ./mvnw -q verify`. Expected: PASS.
- [ ] **Step 5:** Commit `feat(wallet): card authorization, capture, void and refund`.

### Task 9: End to end and documentation

**Files:** Create `tests/e2e/card_test.go`, `docs/decisions/0018`–`0023` (extend this repo; USD replaces BRL; issuer role; holds table; per-account minimum; password login — rejected options from spec §12); modify `docs/decisions/README.md`, `docs/api/wallet-service.openapi.yaml`, `postman/collections/ledger-platform.json`, `README.md`, `docs/architecture/{overview,data-flow}.md`

- [ ] **Step 1:** `TestCardPurchaseEndToEnd`: log in as Ana and admin → create card → authorize `80.00` (available `4920.00`) → capture (owed `80.00`) → refund `30.00` (owed `50.00`). Within 5 s the projection shows card `-50.00` and merchant `50.00`; `POST /admin/reconciliation/run` on the ledger is clean.
- [ ] **Step 2:** `make down && make up`, wait for readiness, `make test-e2e`. Expected: PASS.
- [ ] **Step 3:** Write the ADRs and API docs; add a card section to the README Quick Demo and run its commands as written.
- [ ] **Step 4:** Lint the OpenAPI spec (Redocly command from phase 0), `make lint`, `make test`, then `make down`. Expected: all pass.
- [ ] **Step 5:** Commit `docs: card operations`.
