-- vault_db: the only place a card number exists. The number is stored encrypted (AES-256-GCM) with a
-- keyed hash beside it for lookup (number_index). There is deliberately no CVV column: the code is
-- derived from the number and expiry with a secret key and recomputed when needed.
CREATE SCHEMA IF NOT EXISTS vault_db;

CREATE TABLE vault_db.cards (
    card_id           UUID PRIMARY KEY,
    owner_id          UUID NOT NULL,
    number_ciphertext BYTEA NOT NULL,
    number_index      BYTEA NOT NULL,
    last4             CHAR(4) NOT NULL,
    expiry_month      SMALLINT NOT NULL CHECK (expiry_month BETWEEN 1 AND 12),
    expiry_year       SMALLINT NOT NULL,
    key_version       SMALLINT NOT NULL DEFAULT 1,
    created_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT uq_cards_owner UNIQUE (owner_id),
    CONSTRAINT uq_cards_number_index UNIQUE (number_index)
);
