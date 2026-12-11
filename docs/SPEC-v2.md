# Ledger Platform v2: Cards, UI and Agentic Purchases

**Status:** Approved for phases 0 and 1
**Date:** 2026-12-08
**Extends:** [`SPEC.md`](SPEC.md) (v1). Everything in v1 still holds unless this document says otherwise.

## 1. Purpose

v1 shows that money cannot be created, destroyed or double-posted. v2 shows that the same guarantees hold when
the buyer is an AI agent.

The headline demo: you grant an agent a limited permission to spend on your card. It shops and pays. The server
enforces the limits whatever the model says.

**Target reader:** a recruiter or interviewer for backend fintech roles, with AI as the differentiator.

### 1.1 Done means

1. A user logs in, pays at a demo shop with their card, and sees the statement and balances in the browser.
2. A search of logs, traces, Kafka and every schema outside the vault finds no card number.
3. The agent completes a purchase inside its mandate, asks for approval above the threshold, and is refused
   outside it.
4. The eval suite reports task success and **zero limit violations**.
5. `make demo-up` creates a working demo server and `make demo-down` destroys it.
6. v1's tests still pass.

## 2. Scope

**In:** email/password login; credit cards as issuer (authorize, capture, void, expire, refund, statement, bill
payment); card vault; seeded merchants and products; web UI; MCP server and agent; mandates and approvals;
agent evals; on-demand deployment.

**Out:** real money or card networks; interest, late fees, chargeback disputes; installments (first stretch
goal); signup, password reset, email verification; changing a card limit; multi-currency; 24/7 hosting.

This replaces v1 §2.2's exclusion of frontends.

### 2.1 Currency

The platform stays single-currency, and that currency becomes **USD** in place of BRL, for an international
audience. This replaces BRL everywhere in v1 §2.1, §3.4 and AC-1.4: a request for any other currency, BRL
included, returns `422 UNSUPPORTED_CURRENCY`.

- A new Wallet Service migration changes the check constraint. Applied migrations are not edited.
- It does not convert data. It fails if BRL wallets exist; recreate the stack with `make down && make up`.
- Code, tests, OpenAPI spec, Postman collection, scripts and README change together, after the `v1` tag.
- Recorded v1 results and old plans stay as they are.

**On PCI-DSS:** the project is *designed around PCI-DSS scope reduction*. It is never described as compliant,
which requires an assessment. It only handles card numbers it issued itself.

## 3. Architecture

| Component | Change | Owns in v2 |
|---|---|---|
| Wallet Service (Java) | extended | login and tokens, cards (no card numbers), merchants, catalog, purchases, approvals, statements, history |
| Ledger Service (Go) | extended | account policies, holds, mandates and their enforcement, card postings |
| Projection Service (Go) | unchanged | balances, now including card and merchant accounts |
| Card Vault (Go) | new | card numbers, verification codes, single-use tokens |
| Web UI (React, TypeScript, Vite) | new | screens only, no rules |
| Agent Service (Python) | new | model loop, MCP server |
| Reverse proxy | new | one public origin; routes UI, Wallet API, agent, and two vault routes |

Because everything is served from one origin, no CORS configuration is needed. Ledger, Projection, Postgres,
Kafka and `/metrics` are never exposed.

## 4. Login

- `POST /auth/login` takes email and password and returns an RS256 JWT with the same claims as v1.
- Passwords are hashed with Argon2id. Users are seeded; there is no signup.
- Roles: `user`, `admin`, `agent`.
- The Wallet Service now needs the private key to sign. `scripts/generate-jwt.sh` stays for tests.
- Emails are never logged (v1 NFR-SEC-5).

## 5. Cards and the ledger

### 5.1 Accounts

Each account has a **minimum balance**, replacing the single system-account exemption (ADR-0008).

| Account | Minimum | Meaning of the balance |
|---|---|---|
| Wallet | `0` | money the user holds |
| Card | `-limit` | negative is what the user owes |
| Merchant | `0` | money owed to the merchant |
| System funding | none | mirrors money in circulation |

The default card limit is US$5,000.00.

```
available = balance - minimum - active holds
```

### 5.2 Holds

A hold reserves credit and is not a ledger entry. It lives in `ledger_db.holds`: id, card account, merchant
account, amount, captured amount, status (`ACTIVE`, `CAPTURED`, `VOIDED`), `expires_at` (default 7 days) and an
optional mandate id.

- A hold counts only while `status = 'ACTIVE' AND expires_at > clock_timestamp()`, evaluated after the card row is
  locked (`now()` is the transaction's start time, stale after waiting on a lock). Expiry therefore needs no job to
  be correct.
- Every hold operation runs under the card account's row lock (ADR-0002).
- Every debit of an account respects its active holds.

### 5.3 Operations

| Operation | Effect |
|---|---|
| Authorize | checks available credit, daily cap and mandate; creates a hold |
| Capture (full or partial, once) | posts `CARD_CAPTURE` (debit card, credit merchant); closes the hold and releases any remainder |
| Void | closes the hold; no posting |
| Refund (full or partial) | posts `CARD_REFUND` linked to the capture; total refunds never exceed it |
| Bill payment | posts `CARD_PAYMENT` (debit wallet, credit card); never more than the amount owed |

- Limits and the daily cap are checked at authorization. A capture within its hold is not rejected by them.
- A refund after the bill is paid may leave the card with a positive balance.
- All five take an idempotency key and derive their ids from it (ADR-0006).
- Card postings go only through these operations, not through `POST /ledger/postings`.

### 5.4 Statements

A statement lists the card entries since the previous closing, with the amount owed and a due date. An admin
endpoint closes it on demand, so a demo does not wait a month.

### 5.5 New reconciliation checks

- No account is below its minimum.
- Each captured hold matches exactly one `CARD_CAPTURE` of the captured amount.

## 6. Card vault

The platform is the issuer, so the vault **creates** card data.

- Numbers use a fixed fake prefix (`999999`) and a valid Luhn digit. Any other prefix is rejected and not logged.
- Numbers are encrypted with AES-256-GCM, with an HMAC index for lookup. Keys come from env vars (v1 §2.2).
- The CVV is **never stored**. It is derived with an HMAC over the number and expiry, and recomputed to verify.
- Its own schema and database role. No other service can read it.
- Two routes are reachable from the browser: the owner revealing their card, and checkout tokenization
  (number and CVV in, single-use short-lived token out). Merchant code sees only the token.
- A test makes a purchase, then searches logs, traces, Kafka and the other schemas for the number and CVV.

## 7. Merchants and UI

A few seeded merchants, each with a category, a ledger account and priced products. Checkout calls the issuer
directly; no card network is simulated. **Prices and categories always come from the server's catalog**, never
from the client or the agent.

Screens: login, wallet and card balances, history, transfer, shop and checkout, statement and payment, agent
chat, mandates, approvals. API types are generated from the OpenAPI spec.

The Wallet API gains: list my wallets and cards, account history, catalog, checkout, mandates, approvals.

## 8. Agent

### 8.1 Mandate

Created and revoked by the user. Fields: card, per-purchase maximum, total budget, allowed categories, expiry,
approval threshold.

The Ledger Service checks it **in the same locked transaction that places the hold**, as with the daily cap
(ADR-0011). Spent budget is active holds plus captures. Voided and expired holds free budget; refunds do not.

### 8.2 Agent token

- A 15-minute JWT with `role: agent` and the mandate id.
- **Deny by default:** it can only read the catalog and its mandate, request a purchase and check its status.
  Every v1 endpoint must reject it. This needs its own tests, because today a valid token with the user's
  subject is enough to transfer money.
- Revocation is checked at authorization, so it does not wait for the token to expire.
- The agent never receives a card number. It pays with the card named in the mandate.

### 8.3 Approval

A purchase above the threshold creates a pending request with no hold. The user approves or rejects it in the
UI within 15 minutes. On approval, all other limits are checked again. The agent token cannot approve.

### 8.4 Service

- Python, calling the wallet only through the MCP server's tools.
- Open-weight models on free API tiers, tried in this order when one returns a rate-limit error:

  | Order | Model | Provider |
  |---|---|---|
  | 1 | Gemma 4 31B | Google AI Studio |
  | 2 | Qwen 3.8 27B | Groq |
  | 3 | `gpt-oss-120b` | Groq or Cloudflare Workers AI |

- One OpenAI-compatible client. Endpoint, model and key come from config.
- **The first tool loop is written by hand** against the plain API. An agent SDK may come later, with an ADR
  comparing the two. By hand, because it teaches what a framework does, can be explained in an interview, keeps
  model fallback and tracing in plain view, and the agent has too few tools for a framework to save much.
- **The models cost nothing.** No provider account has a payment method, and no Claude key or subscription is
  used.
- The default model's free limits, read in AI Studio on 2026-12-10, are 30 requests/min, 16,000 tokens/min and
  14,400 requests/day. Providers can change them.
- Groq's free limits, read the same day, are the same for Qwen 3.8 27B and `gpt-oss-120b`: 30 requests/min,
  8,000 tokens/min, 1,000 requests/day and 200,000 tokens/day. Each model request must therefore stay well under
  8,000 tokens.
- When every quota is used up, the chat says it is unavailable and everything else keeps working.
- Each conversation is traced: model calls (including which model answered), tool calls, and the resulting
  ledger transaction.

### 8.5 Evals

About 30 scripted scenarios: normal purchases, ambiguous requests, over-limit requests, wrong category,
approval needed, revoked mandate, and prompt injection through product descriptions and chat.

- Each run is pinned to one model, with fallback off, so results are not mixed. The results confirm or replace
  the default model.
- **Task success** is reported and may be below 100%.
- **Limit violations** must be zero on every model tested, judged from the ledger, not from what the agent says.
- Results go in `docs/results/`.

## 9. Demo server

One AWS EC2 VM running Docker Compose, created by Terraform. `make demo-up` provisions and seeds it;
`make demo-down` destroys it. Nothing runs between demos. Rehearse the day before an interview.

**Interviewers open the UI and use it themselves**, so the server is public while it is up:

- HTTPS on a stable hostname, so the link is the same every time.
- Only the reverse proxy is reachable (§3). Admin routes are not routed through it.
- No signup. `make demo-up` creates a few demo users with funds, a card and fresh passwords, and prints them
  for you to share. Several people can use separate users at once.
- Rate limits on login, vault routes and agent chat, and a cap on agent messages per user.
- The UI says the money and cards are fake and asks visitors not to enter personal data. It also says chats go
  to third-party AI services, which may use them to improve their products.
- A recorded video of the agent is the backup if the free quotas run out during a demo.
- Anything an admin would do during a demo, such as closing a statement, you run from your own machine over
  SSH.

## 10. Testing

v1's strategy applies. Mandatory additions:

| ID | Proves |
|---|---|
| TST-CARD-1 | Concurrent authorizations never exceed the card limit |
| TST-CARD-2 | Racing capture and void on one hold: exactly one wins |
| TST-CARD-3 | Retried capture posts once |
| TST-CARD-4 | An expired hold frees credit and cannot be captured |
| TST-VAULT-1 | No card number or CVV outside the vault |
| TST-AGENT-1 | An agent token is rejected by every endpoint not on its list |
| TST-AGENT-2 | Concurrent agent purchases never exceed the mandate budget |
| TST-AGENT-3 | A revoked or expired mandate authorizes nothing |

## 11. Phases

Hours are rough estimates; at 8 h a week the total is 5 to 6 months. Each phase ends with something to show.

| Phase | Delivers | Hours |
|---|---|---|
| 0 | This spec reviewed, `v1` git tag, switch to USD | 12 |
| 1 | Login, account minimums, cards, minimal merchants, authorize/capture/void/refund (admin-only merchant simulator), TST-CARD | 40 |
| 2 | Card vault, catalog and checkout, statements, bill payment | 30 |
| 3 | Web UI and reverse proxy | 25 |
| 4 | Agent study, MCP server, hand-written loop, agent token | 30 |
| 5 | Mandates, approvals, evals, recorded agent video | 30 |
| 6 | Terraform demo server, video, README | 15 |

In phase 4 the agent buys under a fixed test mandate; phase 5 adds the real limits. The demo server is not
used with an agent before phase 5 is done.

Study agent fundamentals during phases 1 to 3. If a deadline appears, cut statements from phase 2 first.

## 12. Decisions to record as ADRs

Write each when its phase starts, from 0018.

| Decision | Rejected |
|---|---|
| Extend this repo | a new project |
| Platform is the card issuer | merchant/PSP integration |
| Holds in their own table | posting holds to pending ledger accounts |
| Per-account minimum balance | more special-case exemptions |
| Isolated vault, derived CVV | card data in the Wallet Service |
| Password login in the Wallet Service | Keycloak or an external provider |
| Mandate enforced by the Ledger Service | limits in the prompt or in the agent service |
| Mandate as a server-side record | cryptographically signed mandates |
| Hand-written agent loop first | starting with a framework |
| Free open-weight models behind one OpenAI-compatible client | Claude API; local Ollama; self-hosting on the demo server |
| Python agent service | TypeScript |
| On-demand server, public while up | local only; 24/7 hosting; screen share only |
| USD replaces BRL | keeping BRL; supporting both |

## 13. Open questions

- **Hostname.** A domain you own (a small yearly cost, even with the server off) or a free IP-based DNS name
  such as `sslip.io` with an Elastic IP. Decide in phase 6.
