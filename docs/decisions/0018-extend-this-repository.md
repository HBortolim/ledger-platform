# ADR-0018: v2 extends this repository

**Status:** Accepted
**Date:** 2026-12-20

## Context

v2 adds credit cards, statements, bill payment, mandates and an agent on top of what v1 built: a
ledger with row-level locking (ADR-0002), idempotent transfers (ADR-0006), an outbox and a
projection that is exact under replay (ADR-0017), reconciliation and observability. Every card
operation needs those, and each is a place where a money bug would hide.

## Decision

**v2 grows in this repository, one phase at a time, one pull request per task.** The Ledger Service
gains typed accounts and holds; the Wallet Service gains login, cards and merchants; the
Projection Service did not change in phase 1. Each phase keeps the earlier invariants and tests
passing.

## Rejected

- **A new project that imports the ledger.** It would copy or version the locking, idempotency and
  reconciliation code, and the two copies would drift. A bug fixed in one would stay in the other.

## Consequences

- One migration history per service (ADR-0004) keeps growing; applied migrations are never edited.
- The v1 test suites are the regression net for v2: the end-to-end test of phase 1 runs next to
  the v1 ones against the same stack.
- A card is a ledger account, so the projection and reconciliation cover it without new code. The
  phase 1 end-to-end test checks this.
