-- +goose Up
-- A draw records the auditable input and result of a lottery selection.
ALTER TABLE pool.quotas
  ADD CONSTRAINT quotas_id_pool_id_key UNIQUE (id, pool_id);

CREATE TABLE pool.draws (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  pool_id uuid NOT NULL REFERENCES pool.pools (id),
  period integer NOT NULL CHECK (period > 0),
  draw_no integer NOT NULL DEFAULT 1 CHECK (draw_no > 0),
  seed bytea NOT NULL CHECK (octet_length(seed) > 0),
  algorithm text NOT NULL CHECK (length(btrim(algorithm)) > 0),
  policy_version text NOT NULL CHECK (length(btrim(policy_version)) > 0),
  reason_code text NOT NULL CHECK (length(btrim(reason_code)) > 0),
  drawn_at timestamptz NOT NULL DEFAULT now(),
  created_at timestamptz NOT NULL DEFAULT now(),
  UNIQUE (pool_id, period, draw_no),
  UNIQUE (id, pool_id)
);

CREATE TABLE pool.draw_entries (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  draw_id uuid NOT NULL,
  pool_id uuid NOT NULL,
  quota_id uuid NOT NULL,
  position integer NOT NULL CHECK (position > 0),
  selected boolean NOT NULL DEFAULT false,
  selected_rank integer,
  created_at timestamptz NOT NULL DEFAULT now(),
  UNIQUE (draw_id, quota_id),
  UNIQUE (draw_id, position),
  UNIQUE (draw_id, selected_rank),
  CHECK (
    (selected AND selected_rank IS NOT NULL AND selected_rank > 0)
    OR (NOT selected AND selected_rank IS NULL)
  ),
  FOREIGN KEY (draw_id, pool_id) REFERENCES pool.draws (id, pool_id),
  FOREIGN KEY (quota_id, pool_id) REFERENCES pool.quotas (id, pool_id)
);

CREATE INDEX draw_entries_quota_id_idx ON pool.draw_entries (quota_id);

ALTER TABLE pool.allocations
  ADD COLUMN draw_entry_id uuid REFERENCES pool.draw_entries (id);

CREATE INDEX allocations_draw_entry_id_idx ON pool.allocations (draw_entry_id);

-- +goose StatementBegin
CREATE FUNCTION pool.reject_draw_change() RETURNS trigger
LANGUAGE plpgsql
SECURITY DEFINER
SET search_path = pg_catalog, pg_temp
AS $$
BEGIN
  RAISE EXCEPTION 'pool draw records are immutable'
    USING ERRCODE = '55000';
END;
$$;
-- +goose StatementEnd

CREATE TRIGGER draws_immutable
BEFORE UPDATE OR DELETE ON pool.draws
FOR EACH ROW
EXECUTE FUNCTION pool.reject_draw_change();

CREATE TRIGGER draw_entries_immutable
BEFORE UPDATE OR DELETE ON pool.draw_entries
FOR EACH ROW
EXECUTE FUNCTION pool.reject_draw_change();

REVOKE ALL ON pool.draws, pool.draw_entries FROM PUBLIC;
REVOKE ALL ON FUNCTION pool.reject_draw_change() FROM PUBLIC;
GRANT SELECT, INSERT ON pool.draws, pool.draw_entries TO tranche_pool;
GRANT EXECUTE ON FUNCTION pool.reject_draw_change() TO tranche_pool;
