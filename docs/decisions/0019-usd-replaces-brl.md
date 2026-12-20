# ADR-0019: USD replaces BRL

**Status:** Accepted
**Date:** 2026-12-20

## Context

v1 was written for BRL. v2 is a card product shown to people outside Brazil, and card networks and
merchants price in dollars. Supporting two currencies would mean a currency on every ledger entry,
a rule for what may be mixed, and a conversion that nobody has asked for.

## Decision

**The platform has one currency, USD.** `wallets.currency` allows only `USD` (migration
`V4__usd_currency.sql`), the API rejects anything else with `UNSUPPORTED_CURRENCY`, and every
amount is `NUMERIC(19,2)` with exactly two decimals. The default card limit is `5000.00`.

The V4 migration **does not convert** existing wallets. It stops with an error if a non-USD wallet
exists: relabelling a balance of 100.00 BRL as 100.00 USD would change what the money means. The
fix is to recreate the stack (`make down && make up`), which is acceptable for a demo system and
not for a real one.

## Rejected

- **Keeping BRL.** It would leave the product with a currency its audience does not use.
- **Supporting both.** It needs a currency on the ledger, a conversion rate and a rule for
  transfers across currencies, none of which a phase of this size can justify.

## Consequences

- The ledger itself stays currency-agnostic (it stores numbers); the Wallet Service is where USD is
  enforced.
- A second currency later means a new ADR and a ledger change, not a flag.
