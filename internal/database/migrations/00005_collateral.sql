-- +goose Up
CREATE TABLE collateral.collaterals (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  quota_id uuid NOT NULL,
  participant_id uuid NOT NULL,
  collateral_type text NOT NULL CHECK (length(btrim(collateral_type)) > 0),
  description text,
  appraised_value numeric(38, 0) NOT NULL DEFAULT 0 CHECK (appraised_value >= 0),
  currency char(3) NOT NULL CHECK (currency ~ '^[A-Z]{3}$'),
  amount_scale smallint NOT NULL CHECK (amount_scale BETWEEN 0 AND 9),
  state text NOT NULL DEFAULT 'NONE' CHECK (state IN (
    'NONE',
    'PENDING_APPRAISAL',
    'PLEDGED',
    'RELEASED',
    'DEFAULT_TRIGGERED',
    'ENFORCEMENT',
    'LIQUIDATED'
  )),
  policy_version text NOT NULL CHECK (length(btrim(policy_version)) > 0),
  branch_id uuid,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  UNIQUE (id, currency, amount_scale)
);

CREATE INDEX collaterals_quota_id_idx ON collateral.collaterals (quota_id);

CREATE TABLE collateral.liens (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  collateral_id uuid NOT NULL,
  pool_id uuid NOT NULL,
  priority integer NOT NULL CHECK (priority > 0),
  amount numeric(38, 0) NOT NULL CHECK (amount > 0),
  currency char(3) NOT NULL CHECK (currency ~ '^[A-Z]{3}$'),
  amount_scale smallint NOT NULL CHECK (amount_scale BETWEEN 0 AND 9),
  status text NOT NULL DEFAULT 'ACTIVE' CHECK (status IN ('ACTIVE', 'RELEASED', 'ENFORCED')),
  created_at timestamptz NOT NULL DEFAULT now(),
  released_at timestamptz,
  FOREIGN KEY (collateral_id, currency, amount_scale)
    REFERENCES collateral.collaterals (id, currency, amount_scale)
);

CREATE INDEX liens_collateral_id_idx ON collateral.liens (collateral_id);

CREATE TABLE collateral.valuations (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  collateral_id uuid NOT NULL,
  appraised_value numeric(38, 0) NOT NULL CHECK (appraised_value >= 0),
  currency char(3) NOT NULL CHECK (currency ~ '^[A-Z]{3}$'),
  amount_scale smallint NOT NULL CHECK (amount_scale BETWEEN 0 AND 9),
  source text NOT NULL CHECK (length(btrim(source)) > 0),
  valued_at timestamptz NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  FOREIGN KEY (collateral_id, currency, amount_scale)
    REFERENCES collateral.collaterals (id, currency, amount_scale)
);

CREATE INDEX valuations_collateral_id_idx ON collateral.valuations (collateral_id);

-- +goose StatementBegin
CREATE FUNCTION collateral.reject_valuation_change() RETURNS trigger
LANGUAGE plpgsql
SET search_path = pg_catalog, pg_temp
AS $$
BEGIN
  RAISE EXCEPTION 'collateral valuations are immutable; add a new valuation'
    USING ERRCODE = '55000';
END;
$$;
-- +goose StatementEnd

CREATE TRIGGER valuations_immutable
BEFORE UPDATE OR DELETE ON collateral.valuations
FOR EACH ROW
EXECUTE FUNCTION collateral.reject_valuation_change();

CREATE TABLE collateral.defaults (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  quota_id uuid NOT NULL,
  collateral_id uuid,
  state text NOT NULL DEFAULT 'OPEN' CHECK (state IN ('OPEN', 'NOTICE', 'RESTRUCTURED', 'ENFORCEMENT', 'LIQUIDATED', 'RESOLVED')),
  missed_amount numeric(38, 0) NOT NULL CHECK (missed_amount >= 0),
  currency char(3) NOT NULL CHECK (currency ~ '^[A-Z]{3}$'),
  amount_scale smallint NOT NULL CHECK (amount_scale BETWEEN 0 AND 9),
  policy_version text NOT NULL CHECK (length(btrim(policy_version)) > 0),
  reason_code text NOT NULL CHECK (length(btrim(reason_code)) > 0),
  opened_at timestamptz NOT NULL DEFAULT now(),
  resolved_at timestamptz,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  FOREIGN KEY (collateral_id, currency, amount_scale)
    REFERENCES collateral.collaterals (id, currency, amount_scale)
);

CREATE INDEX defaults_quota_id_idx ON collateral.defaults (quota_id);
CREATE INDEX defaults_collateral_id_idx ON collateral.defaults (collateral_id);

CREATE TABLE collateral.actions (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  default_id uuid NOT NULL REFERENCES collateral.defaults (id),
  action_type text NOT NULL CHECK (action_type IN (
    'NOTICE',
    'RESTRUCTURE',
    'REVALUATION',
    'LIEN_HARDENING',
    'ENFORCEMENT',
    'LIQUIDATION',
    'RESOLUTION'
  )),
  status text NOT NULL DEFAULT 'PLANNED' CHECK (status IN ('PLANNED', 'DONE', 'CANCELLED')),
  note text,
  actor_ref text,
  policy_version text NOT NULL CHECK (length(btrim(policy_version)) > 0),
  reason_code text NOT NULL CHECK (length(btrim(reason_code)) > 0),
  created_at timestamptz NOT NULL DEFAULT now(),
  performed_at timestamptz
);

CREATE INDEX actions_default_id_idx ON collateral.actions (default_id);
