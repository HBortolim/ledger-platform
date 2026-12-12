-- Authorization holds on card accounts. A hold reserves credit without moving money: no ledger
-- entry, no outbox event. It is "active" only while status = 'ACTIVE' and expires_at is in the
-- future; EXPIRED is derived at read time and never stored, so an expiry needs no background job.
CREATE TABLE ledger_db.holds (
    id                      UUID PRIMARY KEY,
    card_account_id         UUID NOT NULL REFERENCES ledger_db.account_balances_locked(account_id),
    merchant_account_id     UUID NOT NULL REFERENCES ledger_db.account_balances_locked(account_id),
    amount                  NUMERIC(19, 2) NOT NULL CHECK (amount > 0),
    captured_amount         NUMERIC(19, 2) NOT NULL DEFAULT 0 CHECK (captured_amount >= 0),
    status                  VARCHAR(16) NOT NULL DEFAULT 'ACTIVE'
                            CHECK (status IN ('ACTIVE', 'CAPTURED', 'VOIDED')),
    captured_transaction_id UUID UNIQUE REFERENCES ledger_db.ledger_transactions(id),
    expires_at              TIMESTAMPTZ NOT NULL,
    created_at              TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp()
);

-- The reservation sum for one card reads only its live candidates.
CREATE INDEX idx_holds_card_active ON ledger_db.holds(card_account_id) WHERE status = 'ACTIVE';

-- No DELETE: a hold is history.
GRANT SELECT, INSERT, UPDATE ON TABLE ledger_db.holds TO ledger_app;
