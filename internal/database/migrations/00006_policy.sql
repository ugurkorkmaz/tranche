-- +goose Up
CREATE TABLE policy.policies (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  policy_key text NOT NULL UNIQUE CHECK (policy_key ~ '^[a-z][a-z0-9_.-]*$'),
  name text NOT NULL CHECK (length(btrim(name)) > 0),
  description text,
  status text NOT NULL DEFAULT 'DRAFT' CHECK (status IN ('DRAFT', 'ACTIVE', 'RETIRED')),
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE policy.policy_versions (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  policy_id uuid NOT NULL REFERENCES policy.policies (id),
  version integer NOT NULL CHECK (version > 0),
  expression text NOT NULL CHECK (length(btrim(expression)) > 0),
  input_schema_version text NOT NULL CHECK (length(btrim(input_schema_version)) > 0),
  checksum bytea NOT NULL CHECK (octet_length(checksum) > 0),
  status text NOT NULL DEFAULT 'DRAFT' CHECK (status IN ('DRAFT', 'ACTIVE', 'SUPERSEDED', 'RETIRED')),
  created_by text,
  created_at timestamptz NOT NULL DEFAULT now(),
  activated_at timestamptz,
  UNIQUE (policy_id, version)
);

CREATE UNIQUE INDEX policy_versions_one_active_idx
  ON policy.policy_versions (policy_id)
  WHERE status = 'ACTIVE';

CREATE TABLE policy.eval_traces (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  policy_key text NOT NULL CHECK (length(btrim(policy_key)) > 0),
  policy_version integer NOT NULL CHECK (policy_version > 0),
  reason_code text NOT NULL CHECK (length(btrim(reason_code)) > 0),
  input_digest bytea NOT NULL CHECK (octet_length(input_digest) > 0),
  input_summary jsonb NOT NULL DEFAULT '{}'::jsonb,
  result jsonb,
  duration_us bigint NOT NULL DEFAULT 0 CHECK (duration_us >= 0),
  created_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX eval_traces_policy_idx ON policy.eval_traces (policy_key, policy_version, created_at);

-- +goose StatementBegin
CREATE FUNCTION policy.reject_trace_change() RETURNS trigger
LANGUAGE plpgsql
SET search_path = pg_catalog, pg_temp
AS $$
BEGIN
  RAISE EXCEPTION 'policy evaluation traces are immutable'
    USING ERRCODE = '55000';
END;
$$;
-- +goose StatementEnd

CREATE TRIGGER eval_traces_immutable
BEFORE UPDATE OR DELETE ON policy.eval_traces
FOR EACH ROW
EXECUTE FUNCTION policy.reject_trace_change();
