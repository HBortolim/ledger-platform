-- Typed accounts. The lowest balance an account may reach moves from a hard-coded exemption
-- for the system account (ADR-0008) onto the account's own row, where it is read under the
-- same FOR UPDATE lock as the balance.
--   WALLET   min 0       (every row that exists today)
--   CARD     min -limit  (credit card: may owe up to its limit)
--   MERCHANT min 0
--   SYSTEM   min NULL    (no floor: mirrors all money in circulation, ADR-0008)
ALTER TABLE ledger_db.account_balances_locked
    ADD COLUMN account_type VARCHAR(16) NOT NULL DEFAULT 'WALLET'
        CONSTRAINT chk_account_type CHECK (account_type IN ('WALLET','CARD','MERCHANT','SYSTEM')),
    ADD COLUMN min_balance NUMERIC(19, 2) DEFAULT 0;

UPDATE ledger_db.account_balances_locked
   SET account_type = 'SYSTEM', min_balance = NULL
 WHERE account_id = '00000000-0000-0000-0000-000000000001';
