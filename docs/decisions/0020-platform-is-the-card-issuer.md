# ADR-0020: The platform is the card issuer

**Status:** Accepted
**Date:** 2026-12-20

## Context

A card payment has two sides. A merchant asks for money; the issuer decides whether the cardholder
has the credit and keeps the books. The platform could sit on either side, or between them as a
payment service provider that forwards to someone else's issuer.

## Decision

**The platform is the issuer.** A card is a ledger account whose id is the card's id. The ledger
holds its balance, its credit limit and its holds, and decides every authorization itself.
Merchants are fixed reference data in the Wallet Service, and each has a ledger account.

There is no real merchant yet. In phase 1 an admin plays the merchant through four routes
(`/admin/card-authorizations`, `/capture`, `/void` and `/admin/card-captures/{id}/refunds`). They
are the operations a checkout will call in phase 2, with the same use case and a catalog price.

## Rejected

- **Integrating with a merchant or PSP.** It would put the interesting part (deciding, locking,
  reconciling) in someone else's system, and require credentials and a sandbox.

## Consequences

- The ledger needs account types and per-type rules (ADR-0022) and a place for holds (ADR-0021).
- Card accounts cannot be posted to through the generic `POST /ledger/postings` route
  (`CARD_ACCOUNT_NOT_POSTABLE`); only authorize, capture, void and refund move them.
- The simulator is admin-only and sits under `/admin`, which a public proxy will not route.
