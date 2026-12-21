-- +goose Up
CREATE TABLE pool.pools (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  code text NOT NULL UNIQUE CHECK (length(btrim(code)) > 0),
  name text NOT NULL CHECK (length(btrim(name)) > 0),
  currency char(3) NOT NULL CHECK (currency ~ '^[A-Z]{3}$'),
  amount_scale smallint NOT NULL CHECK (amount_scale BETWEEN 0 AND 9),
  delivery_strategy text NOT NULL CHECK (delivery_strategy IN ('LOTTERY', 'SEQUENTIAL', 'ACCELERATED', 'SPLIT', 'REVISED')),
  status text NOT NULL DEFAULT 'DRAFT' CHECK (status IN ('DRAFT', 'ACTIVE', 'CLOSED')),
  branch_id uuid,
  policy_version text NOT NULL CHECK (length(btrim(policy_version)) > 0),
  starts_on date,
  ends_on date,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  UNIQUE (id, currency, amount_scale),
  CHECK (ends_on IS NULL OR starts_on IS NULL OR ends_on >= starts_on)
);

CREATE TABLE pool.quotas (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  pool_id uuid NOT NULL,
  quota_no text NOT NULL CHECK (length(btrim(quota_no)) > 0),
  participant_id uuid NOT NULL,
  state text NOT NULL DEFAULT 'PENDING' CHECK (state IN (
    'PENDING',
    'ACTIVE',
    'DELINQUENT',
    'ELIGIBLE',
    'SCHEDULED',
    'DELIVERED',
    'RESCHEDULED',
    'EARLY_EXIT_SETTLED',
    'TRANSFERRED',
    'COLLATERAL_DEFAULT'
  )),
  target_amount numeric(38, 0) NOT NULL CHECK (target_amount > 0),
  paid_amount numeric(38, 0) NOT NULL DEFAULT 0 CHECK (paid_amount >= 0),
  installment_amount numeric(38, 0) NOT NULL CHECK (installment_amount > 0),
  installment_count integer NOT NULL CHECK (installment_count > 0),
  target_period integer NOT NULL CHECK (target_period > 0),
  delivery_strategy text NOT NULL CHECK (delivery_strategy IN ('LOTTERY', 'SEQUENTIAL', 'ACCELERATED', 'SPLIT', 'REVISED')),
  currency char(3) NOT NULL CHECK (currency ~ '^[A-Z]{3}$'),
  amount_scale smallint NOT NULL CHECK (amount_scale BETWEEN 0 AND 9),
  branch_id uuid,
  policy_version text NOT NULL CHECK (length(btrim(policy_version)) > 0),
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  UNIQUE (pool_id, quota_no),
  UNIQUE (id, currency, amount_scale),
  UNIQUE (id, pool_id, currency, amount_scale),
  FOREIGN KEY (pool_id, currency, amount_scale)
    REFERENCES pool.pools (id, currency, amount_scale)
);

CREATE TABLE pool.schedules (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  quota_id uuid NOT NULL,
  period_no integer NOT NULL CHECK (period_no > 0),
  due_on date NOT NULL,
  amount numeric(38, 0) NOT NULL CHECK (amount > 0),
  currency char(3) NOT NULL CHECK (currency ~ '^[A-Z]{3}$'),
  amount_scale smallint NOT NULL CHECK (amount_scale BETWEEN 0 AND 9),
  status text NOT NULL DEFAULT 'PLANNED' CHECK (status IN ('PLANNED', 'DUE', 'PAID', 'WAIVED', 'CANCELLED')),
  paid_at timestamptz,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  UNIQUE (quota_id, period_no),
  FOREIGN KEY (quota_id, currency, amount_scale)
    REFERENCES pool.quotas (id, currency, amount_scale)
);

CREATE TABLE pool.allocations (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  quota_id uuid NOT NULL,
  pool_id uuid NOT NULL,
  period integer NOT NULL CHECK (period > 0),
  amount numeric(38, 0) NOT NULL CHECK (amount > 0),
  reserve_amount numeric(38, 0) NOT NULL DEFAULT 0 CHECK (reserve_amount >= 0),
  bridge_amount numeric(38, 0) NOT NULL DEFAULT 0 CHECK (bridge_amount >= 0),
  slipped_amount numeric(38, 0) NOT NULL DEFAULT 0 CHECK (slipped_amount >= 0),
  hold_amount numeric(38, 0) NOT NULL DEFAULT 0 CHECK (hold_amount >= 0),
  currency char(3) NOT NULL CHECK (currency ~ '^[A-Z]{3}$'),
  amount_scale smallint NOT NULL CHECK (amount_scale BETWEEN 0 AND 9),
  state text NOT NULL DEFAULT 'DRAFT' CHECK (state IN (
    'DRAFT',
    'FUNDABILITY_CHECKED',
    'FUNDED_BY_RESERVE',
    'FUNDED_BY_HYBRID_BRIDGE',
    'SLIPPED_RESCHEDULED',
    'ON_HOLD',
    'SETTLEMENT_PENDING',
    'SETTLED',
    'COMPENSATED'
  )),
  policy_version text NOT NULL CHECK (length(btrim(policy_version)) > 0),
  reason_code text NOT NULL CHECK (length(btrim(reason_code)) > 0),
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  UNIQUE (quota_id, period),
  CHECK (reserve_amount + bridge_amount + slipped_amount + hold_amount = amount),
  FOREIGN KEY (quota_id, pool_id, currency, amount_scale)
    REFERENCES pool.quotas (id, pool_id, currency, amount_scale)
);

CREATE INDEX allocations_pool_id_idx ON pool.allocations (pool_id);

CREATE TABLE pool.revisions (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  quota_id uuid NOT NULL,
  effective_period integer NOT NULL CHECK (effective_period > 0),
  old_target_amount numeric(38, 0) NOT NULL CHECK (old_target_amount > 0),
  new_target_amount numeric(38, 0) NOT NULL CHECK (new_target_amount > 0),
  old_installment_amount numeric(38, 0) NOT NULL CHECK (old_installment_amount > 0),
  new_installment_amount numeric(38, 0) NOT NULL CHECK (new_installment_amount > 0),
  old_term_months integer NOT NULL CHECK (old_term_months > 0),
  new_term_months integer NOT NULL CHECK (new_term_months > 0),
  currency char(3) NOT NULL CHECK (currency ~ '^[A-Z]{3}$'),
  amount_scale smallint NOT NULL CHECK (amount_scale BETWEEN 0 AND 9),
  branch_id uuid,
  policy_version text NOT NULL CHECK (length(btrim(policy_version)) > 0),
  reason_code text NOT NULL CHECK (length(btrim(reason_code)) > 0),
  created_at timestamptz NOT NULL DEFAULT now(),
  CHECK (
    old_target_amount <> new_target_amount
    OR old_installment_amount <> new_installment_amount
    OR old_term_months <> new_term_months
  ),
  FOREIGN KEY (quota_id, currency, amount_scale)
    REFERENCES pool.quotas (id, currency, amount_scale)
);

CREATE INDEX revisions_quota_id_idx ON pool.revisions (quota_id);

-- +goose StatementBegin
CREATE FUNCTION pool.reject_revision_change() RETURNS trigger
LANGUAGE plpgsql
SET search_path = pg_catalog, pg_temp
AS $$
BEGIN
  RAISE EXCEPTION 'pool revisions are immutable; add a new revision'
    USING ERRCODE = '55000';
END;
$$;
-- +goose StatementEnd

CREATE TRIGGER revisions_immutable
BEFORE UPDATE OR DELETE ON pool.revisions
FOR EACH ROW
EXECUTE FUNCTION pool.reject_revision_change();

CREATE TABLE pool.exits (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  quota_id uuid NOT NULL,
  settlement_mode text NOT NULL CHECK (settlement_mode IN ('LUMP_SUM', 'INSTALLMENTS')),
  principal_base numeric(38, 0) NOT NULL CHECK (principal_base >= 0),
  withheld_amount numeric(38, 0) NOT NULL DEFAULT 0 CHECK (withheld_amount >= 0),
  settlement_amount numeric(38, 0) NOT NULL CHECK (settlement_amount >= 0),
  currency char(3) NOT NULL CHECK (currency ~ '^[A-Z]{3}$'),
  amount_scale smallint NOT NULL CHECK (amount_scale BETWEEN 0 AND 9),
  state text NOT NULL DEFAULT 'REQUESTED' CHECK (state IN ('REQUESTED', 'APPROVED', 'SETTLING', 'SETTLED', 'CANCELLED')),
  policy_version text NOT NULL CHECK (length(btrim(policy_version)) > 0),
  reason_code text NOT NULL CHECK (length(btrim(reason_code)) > 0),
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  CHECK (withheld_amount <= principal_base),
  CHECK (settlement_amount <= principal_base),
  FOREIGN KEY (quota_id, currency, amount_scale)
    REFERENCES pool.quotas (id, currency, amount_scale)
);

CREATE INDEX exits_quota_id_idx ON pool.exits (quota_id);

CREATE TABLE pool.transfers (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  quota_id uuid NOT NULL,
  from_participant_id uuid NOT NULL,
  to_participant_id uuid NOT NULL,
  transfer_fee numeric(38, 0) NOT NULL DEFAULT 0 CHECK (transfer_fee >= 0),
  fee_payer text NOT NULL CHECK (fee_payer IN ('NONE', 'TRANSFEROR', 'TRANSFEREE', 'SHARED')),
  currency char(3) NOT NULL CHECK (currency ~ '^[A-Z]{3}$'),
  amount_scale smallint NOT NULL CHECK (amount_scale BETWEEN 0 AND 9),
  state text NOT NULL DEFAULT 'REQUESTED' CHECK (state IN ('REQUESTED', 'COLLATERAL_VERIFIED', 'APPROVED', 'COMPLETED', 'CANCELLED')),
  policy_version text NOT NULL CHECK (length(btrim(policy_version)) > 0),
  reason_code text NOT NULL CHECK (length(btrim(reason_code)) > 0),
  created_at timestamptz NOT NULL DEFAULT now(),
  completed_at timestamptz,
  CHECK (from_participant_id <> to_participant_id),
  CHECK (fee_payer <> 'NONE' OR transfer_fee = 0),
  FOREIGN KEY (quota_id, currency, amount_scale)
    REFERENCES pool.quotas (id, currency, amount_scale)
);

CREATE INDEX transfers_quota_id_idx ON pool.transfers (quota_id);
