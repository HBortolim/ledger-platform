-- Login accounts (SPEC-v2 4.1). Emails are stored normalized (trimmed, lower case), so a plain
-- unique constraint is enough. password_hash holds an Argon2id hash, never the password.
CREATE TABLE wallet_db.users (
    id            UUID PRIMARY KEY,
    email         VARCHAR(254) NOT NULL UNIQUE,
    password_hash VARCHAR(255) NOT NULL,
    role          VARCHAR(16)  NOT NULL CHECK (role IN ('user', 'admin')),
    created_at    TIMESTAMPTZ  NOT NULL DEFAULT now()
);

-- No UPDATE or DELETE: this phase only seeds and reads users.
GRANT SELECT, INSERT ON TABLE wallet_db.users TO wallet_app;
