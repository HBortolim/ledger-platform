# ADR-0022: A minimum balance on every account

**Status:** Accepted
**Date:** 2026-12-20
**Amends:** [ADR-0008](0008-system-account-may-overdraw.md)

## Context

ADR-0008 made one account, the system funding account, exempt from the "no overdraft" rule, by
comparing the account id with a configured value. A credit card is the opposite of a wallet: it
is meant to go negative, down to its limit. A second exemption would be a second special case in
the most sensitive check in the ledger, and a third would follow.

## Decision

**Each account carries its own minimum balance, and the posting code has no special cases.**
`account_balances_locked` gains `account_type` and `min_balance`, read under the same `FOR UPDATE`
lock as the balance (migration `0007_account_policies`).

| Type | Minimum | The balance means |
|---|---|---|
| `WALLET` | `0` | money the user holds |
| `CARD` | `-limit` | negative is what the user owes |
| `MERCHANT` | `0` | money owed to the merchant |
| `SYSTEM` | none (`NULL`) | mirrors the money in circulation |

```
available = balance - minimum - active holds
```

A debit is allowed if it leaves the balance at or above `minimum + active holds`. The system
account is the row with a `NULL` minimum, so ADR-0008 still holds: its behaviour is now data, not
code.

## Rejected

- **More exemptions by account id.** Each one is a branch to get wrong, and the card limit is a
  value that differs per account.

## Consequences

- Reconciliation checks that no account is below its minimum (`belowMinimum`), so a bug in the
  posting code cannot hide.
- A card account must be created with its limit (`POST /ledger/accounts`) before it is used.
- ADR-0008 stays accepted; its section on the exemption now points here.
