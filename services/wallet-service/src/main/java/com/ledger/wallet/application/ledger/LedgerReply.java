package com.ledger.wallet.application.ledger;

import java.time.Instant;

/** What the ledger answered to a card operation. An unreachable ledger is an exception, not a reply. */
public sealed interface LedgerReply {

    /** The operation happened now or already had; {@code at} is when the ledger recorded it. */
    record Ok(Instant at) implements LedgerReply {}

    /** The ledger refused: {@code code} is its error code, e.g. INSUFFICIENT_CREDIT. */
    record Rejected(int status, String code, String message) implements LedgerReply {}
}
