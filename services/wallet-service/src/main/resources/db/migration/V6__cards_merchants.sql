-- A user has at most one card. The card id is also its ledger account id.
CREATE TABLE wallet_db.cards (
    id           UUID PRIMARY KEY,
    owner_id     UUID NOT NULL UNIQUE,
    credit_limit NUMERIC(19, 2) NOT NULL CHECK (credit_limit > 0),
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- Merchants are fixed reference data in this phase. The ledger account of each is created
-- lazily, before the first authorization, so the service starts without the ledger.
CREATE TABLE wallet_db.merchants (
    id         UUID PRIMARY KEY,
    name       VARCHAR(80) NOT NULL UNIQUE,
    category   VARCHAR(32) NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

INSERT INTO wallet_db.merchants (id, name, category) VALUES
    ('20000000-0000-0000-0000-000000000001', 'Volt Electronics', 'ELECTRONICS'),
    ('20000000-0000-0000-0000-000000000002', 'Page Turner',      'BOOKS'),
    ('20000000-0000-0000-0000-000000000003', 'Green Basket',     'GROCERIES');

GRANT SELECT, INSERT ON TABLE wallet_db.cards TO wallet_app;
GRANT SELECT ON TABLE wallet_db.merchants TO wallet_app;
