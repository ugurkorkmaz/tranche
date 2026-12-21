-- +goose Up
-- One isolated schema per module. No schema name ends with _schema.
CREATE SCHEMA ledger;
CREATE SCHEMA pool;
CREATE SCHEMA liquidity;
CREATE SCHEMA collateral;
CREATE SCHEMA policy;
CREATE SCHEMA runtime;

-- The shared public schema is not part of the module API.
REVOKE ALL ON SCHEMA public FROM PUBLIC;

-- +goose StatementBegin
DO $$
DECLARE
  role_name text;
BEGIN
  FOREACH role_name IN ARRAY ARRAY[
    'tranche_ledger',
    'tranche_pool',
    'tranche_liquidity',
    'tranche_collateral',
    'tranche_policy',
    'tranche_runtime'
  ]
  LOOP
    IF NOT EXISTS (SELECT 1 FROM pg_catalog.pg_roles WHERE rolname = role_name) THEN
      BEGIN
        EXECUTE format(
          'CREATE ROLE %I NOLOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS',
          role_name
        );
      EXCEPTION
        WHEN unique_violation OR duplicate_object THEN
          NULL;
      END;
    END IF;
  END LOOP;
END
$$;
-- +goose StatementEnd
