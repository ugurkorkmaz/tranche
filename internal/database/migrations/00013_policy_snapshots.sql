-- +goose Up
CREATE TABLE policy.signing_keys (
  id text PRIMARY KEY CHECK (length(btrim(id)) > 0),
  algorithm text NOT NULL CHECK (length(btrim(algorithm)) > 0),
  public_key bytea NOT NULL CHECK (octet_length(public_key) > 0),
  status text NOT NULL DEFAULT 'ACTIVE' CHECK (status IN ('ACTIVE', 'RETIRED')),
  created_at timestamptz NOT NULL DEFAULT now(),
  retired_at timestamptz,
  CHECK (status <> 'RETIRED' OR retired_at IS NOT NULL)
);

CREATE TABLE policy.policy_snapshots (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  policy_version_id uuid NOT NULL UNIQUE REFERENCES policy.policy_versions (id),
  payload bytea NOT NULL CHECK (octet_length(payload) > 0),
  payload_checksum bytea NOT NULL CHECK (octet_length(payload_checksum) > 0),
  signature_algorithm text NOT NULL CHECK (length(btrim(signature_algorithm)) > 0),
  signing_key_id text NOT NULL REFERENCES policy.signing_keys (id),
  signature bytea NOT NULL CHECK (octet_length(signature) > 0),
  signed_at timestamptz NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX policy_snapshots_signing_key_id_idx
  ON policy.policy_snapshots (signing_key_id);

ALTER TABLE policy.eval_traces
  ADD COLUMN snapshot_id uuid REFERENCES policy.policy_snapshots (id);

CREATE INDEX eval_traces_snapshot_id_idx ON policy.eval_traces (snapshot_id);

-- +goose StatementBegin
CREATE FUNCTION policy.guard_signing_key_update() RETURNS trigger
LANGUAGE plpgsql
SECURITY DEFINER
SET search_path = pg_catalog, pg_temp
AS $$
BEGIN
  IF NEW.id IS DISTINCT FROM OLD.id
     OR NEW.algorithm IS DISTINCT FROM OLD.algorithm
     OR NEW.public_key IS DISTINCT FROM OLD.public_key
     OR NEW.created_at IS DISTINCT FROM OLD.created_at THEN
    RAISE EXCEPTION 'signing key material is immutable'
      USING ERRCODE = '55000';
  END IF;

  IF OLD.status = 'RETIRED' AND NEW.status IS DISTINCT FROM OLD.status THEN
    RAISE EXCEPTION 'retired signing keys cannot be reactivated'
      USING ERRCODE = '55000';
  END IF;

  RETURN NEW;
END;
$$;
-- +goose StatementEnd

CREATE TRIGGER signing_keys_guard_update
BEFORE UPDATE ON policy.signing_keys
FOR EACH ROW
EXECUTE FUNCTION policy.guard_signing_key_update();

-- +goose StatementBegin
CREATE FUNCTION policy.guard_policy_version_update() RETURNS trigger
LANGUAGE plpgsql
SECURITY DEFINER
SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
  has_snapshot boolean;
BEGIN
  SELECT EXISTS (
    SELECT 1 FROM policy.policy_snapshots WHERE policy_version_id = OLD.id
  ) INTO has_snapshot;

  IF OLD.status <> 'DRAFT' OR has_snapshot THEN
    IF NEW.id IS DISTINCT FROM OLD.id
       OR NEW.policy_id IS DISTINCT FROM OLD.policy_id
       OR NEW.version IS DISTINCT FROM OLD.version
       OR NEW.expression IS DISTINCT FROM OLD.expression
       OR NEW.input_schema_version IS DISTINCT FROM OLD.input_schema_version
       OR NEW.checksum IS DISTINCT FROM OLD.checksum
       OR NEW.created_by IS DISTINCT FROM OLD.created_by
       OR NEW.created_at IS DISTINCT FROM OLD.created_at THEN
      RAISE EXCEPTION 'policy version content is immutable after draft or signing'
        USING ERRCODE = '55000';
    END IF;
  END IF;

  IF OLD.status = 'ACTIVE' AND NEW.status = 'DRAFT' THEN
    RAISE EXCEPTION 'active policy version cannot return to draft'
      USING ERRCODE = '55000';
  END IF;

  IF OLD.status IN ('SUPERSEDED', 'RETIRED') AND NEW.status IS DISTINCT FROM OLD.status THEN
    RAISE EXCEPTION 'final policy version status is immutable'
      USING ERRCODE = '55000';
  END IF;

  RETURN NEW;
END;
$$;
-- +goose StatementEnd

CREATE TRIGGER policy_versions_guard_update
BEFORE UPDATE ON policy.policy_versions
FOR EACH ROW
EXECUTE FUNCTION policy.guard_policy_version_update();

-- +goose StatementBegin
CREATE FUNCTION policy.reject_snapshot_change() RETURNS trigger
LANGUAGE plpgsql
SECURITY DEFINER
SET search_path = pg_catalog, pg_temp
AS $$
BEGIN
  RAISE EXCEPTION 'policy snapshots are immutable'
    USING ERRCODE = '55000';
END;
$$;
-- +goose StatementEnd

CREATE TRIGGER policy_snapshots_immutable
BEFORE UPDATE OR DELETE ON policy.policy_snapshots
FOR EACH ROW
EXECUTE FUNCTION policy.reject_snapshot_change();

-- +goose StatementBegin
CREATE FUNCTION policy.require_trace_snapshot() RETURNS trigger
LANGUAGE plpgsql
SECURITY DEFINER
SET search_path = pg_catalog, pg_temp
AS $$
BEGIN
  IF NEW.snapshot_id IS NULL THEN
    RAISE EXCEPTION 'policy evaluation trace requires a snapshot_id'
      USING ERRCODE = '23502';
  END IF;

  RETURN NEW;
END;
$$;
-- +goose StatementEnd

CREATE TRIGGER eval_traces_require_snapshot
BEFORE INSERT ON policy.eval_traces
FOR EACH ROW
EXECUTE FUNCTION policy.require_trace_snapshot();

-- +goose StatementBegin
CREATE FUNCTION policy.assert_active_version_snapshot() RETURNS trigger
LANGUAGE plpgsql
SECURITY DEFINER
SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
  v_status text;
BEGIN
  SELECT status INTO v_status
    FROM policy.policy_versions
   WHERE id = NEW.id;

  IF NOT FOUND OR v_status <> 'ACTIVE' THEN
    RETURN NULL;
  END IF;

  IF NOT EXISTS (
    SELECT 1 FROM policy.policy_snapshots WHERE policy_version_id = NEW.id
  ) THEN
    RAISE EXCEPTION 'active policy version % must have a signed snapshot', NEW.id
      USING ERRCODE = '23514';
  END IF;

  RETURN NULL;
END;
$$;
-- +goose StatementEnd

CREATE CONSTRAINT TRIGGER policy_versions_active_snapshot_check
AFTER INSERT OR UPDATE ON policy.policy_versions
DEFERRABLE INITIALLY DEFERRED
FOR EACH ROW
EXECUTE FUNCTION policy.assert_active_version_snapshot();

REVOKE ALL ON policy.signing_keys, policy.policy_snapshots FROM PUBLIC;
REVOKE ALL ON FUNCTION policy.guard_signing_key_update() FROM PUBLIC;
REVOKE ALL ON FUNCTION policy.guard_policy_version_update() FROM PUBLIC;
REVOKE ALL ON FUNCTION policy.reject_snapshot_change() FROM PUBLIC;
REVOKE ALL ON FUNCTION policy.require_trace_snapshot() FROM PUBLIC;
REVOKE ALL ON FUNCTION policy.assert_active_version_snapshot() FROM PUBLIC;

GRANT SELECT, INSERT, UPDATE ON policy.signing_keys TO tranche_policy;
GRANT SELECT, INSERT ON policy.policy_snapshots TO tranche_policy;
GRANT EXECUTE ON FUNCTION policy.guard_signing_key_update() TO tranche_policy;
GRANT EXECUTE ON FUNCTION policy.guard_policy_version_update() TO tranche_policy;
GRANT EXECUTE ON FUNCTION policy.reject_snapshot_change() TO tranche_policy;
GRANT EXECUTE ON FUNCTION policy.require_trace_snapshot() TO tranche_policy;
GRANT EXECUTE ON FUNCTION policy.assert_active_version_snapshot() TO tranche_policy;
