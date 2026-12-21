-- +goose Up
-- Integrity triggers can fire at commit time, after the coordinator has moved
-- to another module role. Run them as the migration owner with a fixed
-- search_path so they can still read their own schema.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION ledger.assert_transaction_balanced() RETURNS trigger
LANGUAGE plpgsql
SECURITY DEFINER
SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
  debit_total numeric(38, 0);
  credit_total numeric(38, 0);
BEGIN
  SELECT COALESCE(SUM(debit), 0), COALESCE(SUM(credit), 0)
    INTO debit_total, credit_total
    FROM ledger.entries
   WHERE transaction_id = NEW.transaction_id;

  IF debit_total = 0 OR debit_total <> credit_total THEN
    RAISE EXCEPTION 'ledger transaction % is not balanced', NEW.transaction_id
      USING ERRCODE = '23514';
  END IF;

  RETURN NULL;
END;
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION ledger.reject_journal_change() RETURNS trigger
LANGUAGE plpgsql
SECURITY DEFINER
SET search_path = pg_catalog, pg_temp
AS $$
BEGIN
  RAISE EXCEPTION 'ledger journal rows are immutable; use a reversing entry'
    USING ERRCODE = '55000';
END;
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION pool.reject_revision_change() RETURNS trigger
LANGUAGE plpgsql
SECURITY DEFINER
SET search_path = pg_catalog, pg_temp
AS $$
BEGIN
  RAISE EXCEPTION 'pool revisions are immutable; add a new revision'
    USING ERRCODE = '55000';
END;
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION collateral.reject_valuation_change() RETURNS trigger
LANGUAGE plpgsql
SECURITY DEFINER
SET search_path = pg_catalog, pg_temp
AS $$
BEGIN
  RAISE EXCEPTION 'collateral valuations are immutable; add a new valuation'
    USING ERRCODE = '55000';
END;
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION policy.reject_trace_change() RETURNS trigger
LANGUAGE plpgsql
SECURITY DEFINER
SET search_path = pg_catalog, pg_temp
AS $$
BEGIN
  RAISE EXCEPTION 'policy evaluation traces are immutable'
    USING ERRCODE = '55000';
END;
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION runtime.reject_audit_change() RETURNS trigger
LANGUAGE plpgsql
SECURITY DEFINER
SET search_path = pg_catalog, pg_temp
AS $$
BEGIN
  RAISE EXCEPTION 'runtime audit logs are immutable'
    USING ERRCODE = '55000';
END;
$$;
-- +goose StatementEnd
