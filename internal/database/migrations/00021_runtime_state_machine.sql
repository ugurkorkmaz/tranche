-- +goose Up
CREATE TABLE runtime.entity_states (
  machine_key text NOT NULL CHECK (length(btrim(machine_key)) > 0),
  entity_id uuid NOT NULL,
  state text NOT NULL CHECK (length(btrim(state)) > 0),
  policy_version text,
  reason_code text,
  updated_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (machine_key, entity_id)
);

CREATE TABLE runtime.state_transitions (
  id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  machine_key text NOT NULL CHECK (length(btrim(machine_key)) > 0),
  entity_id uuid NOT NULL,
  from_state text NOT NULL,
  to_state text NOT NULL CHECK (length(btrim(to_state)) > 0),
  policy_version text,
  reason_code text,
  metadata jsonb NOT NULL DEFAULT '{}'::jsonb,
  created_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX state_transitions_entity_idx
  ON runtime.state_transitions (machine_key, entity_id, id);

-- +goose StatementBegin
CREATE FUNCTION runtime.reject_state_transition_change() RETURNS trigger
LANGUAGE plpgsql
SECURITY DEFINER
SET search_path = pg_catalog, pg_temp
AS $$
BEGIN
  RAISE EXCEPTION 'runtime state transitions are immutable'
    USING ERRCODE = '55000';
END;
$$;
-- +goose StatementEnd

CREATE TRIGGER state_transitions_immutable
BEFORE UPDATE OR DELETE ON runtime.state_transitions
FOR EACH ROW
EXECUTE FUNCTION runtime.reject_state_transition_change();

REVOKE ALL ON runtime.entity_states, runtime.state_transitions FROM PUBLIC;
REVOKE ALL ON FUNCTION runtime.reject_state_transition_change() FROM PUBLIC;
GRANT SELECT, INSERT, UPDATE ON runtime.entity_states TO tranche_runtime;
GRANT SELECT, INSERT ON runtime.state_transitions TO tranche_runtime;
GRANT EXECUTE ON FUNCTION runtime.reject_state_transition_change() TO tranche_runtime;
