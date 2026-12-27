-- +goose Up
-- Server-owned policy bindings keyed by (pool_id, operation). pool_id is
-- validated through the pool coordinator transaction and intentionally has no
-- cross-schema foreign key.
CREATE TABLE policy.policy_bindings (
  pool_id uuid NOT NULL,
  operation text NOT NULL CHECK (operation IN ('ALLOCATION', 'REVISION', 'TRANSFER')),
  policy_version_id uuid NOT NULL REFERENCES policy.policy_versions (id),
  bound_by text NOT NULL CHECK (length(btrim(bound_by)) > 0),
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (pool_id, operation)
);

CREATE INDEX policy_bindings_policy_version_id_idx
  ON policy.policy_bindings (policy_version_id);

-- +goose StatementBegin
CREATE FUNCTION policy.guard_policy_binding_update() RETURNS trigger
LANGUAGE plpgsql
SECURITY DEFINER
SET search_path = pg_catalog, pg_temp
AS $$
BEGIN
  IF NEW.pool_id IS DISTINCT FROM OLD.pool_id
     OR NEW.operation IS DISTINCT FROM OLD.operation
     OR NEW.created_at IS DISTINCT FROM OLD.created_at THEN
    RAISE EXCEPTION 'policy binding key is immutable'
      USING ERRCODE = '55000';
  END IF;

  RETURN NEW;
END;
$$;
-- +goose StatementEnd

CREATE TRIGGER policy_bindings_guard_update
BEFORE UPDATE ON policy.policy_bindings
FOR EACH ROW
EXECUTE FUNCTION policy.guard_policy_binding_update();

REVOKE ALL ON policy.policy_bindings FROM PUBLIC;
REVOKE ALL ON FUNCTION policy.guard_policy_binding_update() FROM PUBLIC;
GRANT SELECT, INSERT, UPDATE ON policy.policy_bindings TO tranche_policy;
GRANT EXECUTE ON FUNCTION policy.guard_policy_binding_update() TO tranche_policy;

-- +goose Down
DROP TRIGGER IF EXISTS policy_bindings_guard_update ON policy.policy_bindings;
DROP FUNCTION IF EXISTS policy.guard_policy_binding_update();
DROP TABLE IF EXISTS policy.policy_bindings;
