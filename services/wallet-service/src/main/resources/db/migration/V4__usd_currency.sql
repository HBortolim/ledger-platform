-- USD replaces BRL (SPEC-v2 2.1). No data is converted: relabelling balances would change what they mean.
DO $$
BEGIN
  IF EXISTS (SELECT 1 FROM wallet_db.wallets WHERE currency <> 'USD') THEN
    RAISE EXCEPTION 'non-USD wallets exist; recreate the stack with: make down && make up';
  END IF;
END
$$;

ALTER TABLE wallet_db.wallets DROP CONSTRAINT wallets_currency_check;
ALTER TABLE wallet_db.wallets ADD CONSTRAINT wallets_currency_check CHECK (currency = 'USD');
