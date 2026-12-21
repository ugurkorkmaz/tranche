-- +goose Up
-- The ledger owns idempotency keys. A claim can be completed once by setting
-- the response fields; the claim fields and completed rows stay immutable.
GRANT UPDATE (response_status, response_body, completed_at)
  ON ledger.idempotency_keys TO tranche_ledger;

-- +goose StatementBegin
CREATE FUNCTION ledger.guard_idempotency_update() RETURNS trigger
LANGUAGE plpgsql
SECURITY DEFINER
SET search_path = pg_catalog, pg_temp
AS $$
BEGIN
  IF NEW.scope IS DISTINCT FROM OLD.scope
     OR NEW.idempotency_key IS DISTINCT FROM OLD.idempotency_key
     OR NEW.request_hash IS DISTINCT FROM OLD.request_hash
     OR NEW.created_at IS DISTINCT FROM OLD.created_at THEN
    RAISE EXCEPTION 'idempotency claim fields are immutable'
      USING ERRCODE = '55000';
  END IF;

  IF OLD.completed_at IS NOT NULL THEN
    RAISE EXCEPTION 'completed idempotency responses are immutable'
      USING ERRCODE = '55000';
  END IF;

  RETURN NEW;
END;
$$;
-- +goose StatementEnd

CREATE TRIGGER idempotency_keys_guard_update
BEFORE UPDATE ON ledger.idempotency_keys
FOR EACH ROW
EXECUTE FUNCTION ledger.guard_idempotency_update();

REVOKE ALL ON FUNCTION ledger.guard_idempotency_update() FROM PUBLIC;
GRANT EXECUTE ON FUNCTION ledger.guard_idempotency_update() TO tranche_ledger;
