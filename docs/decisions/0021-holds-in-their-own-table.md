# ADR-0021: Holds live in their own table

**Status:** Accepted
**Date:** 2026-12-20

## Context

An authorization reserves credit without moving money. It may be captured in full, in part, or
never, and an unused one has to stop counting after a while. Two shapes were possible: post the
reservation to a "pending" ledger account, or keep it as a separate record.

## Decision

**A hold is a row in `ledger_db.holds`, not a ledger entry.** It has the card, the merchant, the
amount, the captured amount, a status (`ACTIVE`, `CAPTURED`, `VOIDED`), `expires_at` (7 days by
default) and, once captured, the capture's transaction id.

- A hold counts against a card only while `status = 'ACTIVE' AND expires_at > clock_timestamp()`,
  evaluated **after** the card's row is locked. `now()` is the transaction's start time and would
  be stale after waiting on the lock. `EXPIRED` is derived when a hold is read and never stored, so
  an expiry needs no job to be correct.
- Every hold operation (authorize, capture, void) runs under the card's `FOR UPDATE` lock
  (ADR-0002), together with the balance check it depends on.
- A hold is captured once. The remainder of a partial capture is released.
- A hold produces no ledger entry and no outbox event. Only the capture does.
- `ledger_app` cannot `DELETE` a hold: it is history.

## Rejected

- **Posting holds to pending accounts.** Every hold would be two entries and two events, and the
  projection would have to know about them. Releasing a hold would be another posting, and an
  expiry would need a job to post it.

## Consequences

- `available = balance - minimum - active holds` has to be computed in the ledger, under the lock,
  and the same sum guards every debit of the card.
- Reconciliation needs its own check that each captured hold matches exactly one capture posting
  of the same amount (`captureMismatch`).
- Reusing a hold id with a different request is `409 HOLD_CONFLICT`, never a silent success.
