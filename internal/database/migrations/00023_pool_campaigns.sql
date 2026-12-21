-- +goose Up
CREATE TABLE pool.campaigns (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  code text NOT NULL UNIQUE CHECK (length(btrim(code)) > 0),
  name text NOT NULL CHECK (length(btrim(name)) > 0),
  description text NOT NULL DEFAULT '',
  product_type text NOT NULL CHECK (length(btrim(product_type)) > 0),
  status text NOT NULL DEFAULT 'DRAFT' CHECK (status IN ('DRAFT', 'ACTIVE', 'ARCHIVED')),
  currency char(3) NOT NULL CHECK (currency ~ '^[A-Z]{3}$'),
  amount_scale smallint NOT NULL CHECK (amount_scale BETWEEN 0 AND 9),
  term_months integer NOT NULL CHECK (term_months BETWEEN 1 AND 360),
  installment_amount numeric(38, 0) NOT NULL CHECK (installment_amount > 0),
  target_amount numeric(38, 0) NOT NULL CHECK (target_amount > 0),
  target_period integer NOT NULL CHECK (target_period > 0),
  delivery_strategy text NOT NULL CHECK (delivery_strategy IN ('LOTTERY', 'SEQUENTIAL', 'ACCELERATED', 'SPLIT', 'REVISED')),
  split_count integer NOT NULL DEFAULT 2 CHECK (split_count BETWEEN 1 AND 24),
  early_exit_allowed boolean NOT NULL DEFAULT true,
  transfer_allowed boolean NOT NULL DEFAULT true,
  revision_allowed boolean NOT NULL DEFAULT true,
  reserve_target numeric(38, 0) NOT NULL DEFAULT 0 CHECK (reserve_target >= 0),
  bridge_cap numeric(38, 0) NOT NULL DEFAULT 0 CHECK (bridge_cap >= 0),
  bridge_fee_bps integer NOT NULL DEFAULT 0 CHECK (bridge_fee_bps BETWEEN 0 AND 100000),
  policy_version text NOT NULL CHECK (length(btrim(policy_version)) > 0),
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  CHECK (target_period <= term_months)
);

CREATE INDEX campaigns_status_idx ON pool.campaigns (status, code);

REVOKE ALL ON pool.campaigns FROM PUBLIC;
GRANT SELECT, INSERT, UPDATE ON pool.campaigns TO tranche_pool;
