DO $$
BEGIN
  IF NOT EXISTS (SELECT FROM pg_roles WHERE rolname = 'vault_app') THEN
    CREATE ROLE vault_app LOGIN PASSWORD 'vault_app';
  END IF;
END
$$;

GRANT USAGE ON SCHEMA vault_db TO vault_app;

-- Insert and read only: a card is never updated or deleted by the service.
GRANT SELECT, INSERT ON TABLE vault_db.cards TO vault_app;
