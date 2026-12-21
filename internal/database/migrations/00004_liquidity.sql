-- +goose Up
CREATE TABLE liquidity.reserves (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  pool_id uuid NOT NULL UNIQUE,
  currency char(3) NOT NULL CHECK (currency ~ '^[A-Z]{3}$'),
  amount_scale smallint NOT NULL CHECK (amount_scale BETWEEN 0 AND 9),
  target_amount numeric(38, 0) NOT NULL CHECK (target_amount >= 0),
  available_amount numeric(38, 0) NOT NULL DEFAULT 0 CHECK (available_amount >= 0),
  policy_version text NOT NULL CHECK (length(btrim(policy_version)) > 0),
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE liquidity.bridge_facilities (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  code text NOT NULL UNIQUE CHECK (length(btrim(code)) > 0),
  provider_name text NOT NULL CHECK (length(btrim(provider_name)) > 0),
  currency char(3) NOT NULL CHECK (currency ~ '^[A-Z]{3}$'),
  amount_scale smallint NOT NULL CHECK (amount_scale BETWEEN 0 AND 9),
  cap_amount numeric(38, 0) NOT NULL CHECK (cap_amount > 0),
  fee_bps integer NOT NULL DEFAULT 0 CHECK (fee_bps BETWEEN 0 AND 100000),
  status text NOT NULL DEFAULT 'ACTIVE' CHECK (status IN ('ACTIVE', 'SUSPENDED', 'CLOSED')),
  policy_version text NOT NULL CHECK (length(btrim(policy_version)) > 0),
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  UNIQUE (id, currency, amount_scale)
);

CREATE TABLE liquidity.bridge_tranches (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  facility_id uuid NOT NULL,
  pool_id uuid NOT NULL,
  principal_amount numeric(38, 0) NOT NULL CHECK (principal_amount > 0),
  outstanding_amount numeric(38, 0) NOT NULL CHECK (outstanding_amount >= 0),
  currency char(3) NOT NULL CHECK (currency ~ '^[A-Z]{3}$'),
  amount_scale smallint NOT NULL CHECK (amount_scale BETWEEN 0 AND 9),
  state text NOT NULL DEFAULT 'AVAILABLE' CHECK (state IN (
    'AVAILABLE',
    'DRAWN',
    'PARTIALLY_REPAID',
    'REPAID',
    'CAPPED_REJECTED',
    'OVERDUE_ESCALATED'
  )),
  opened_at timestamptz,
  due_on date,
  repaid_at timestamptz,
  policy_version text NOT NULL CHECK (length(btrim(policy_version)) > 0),
  reason_code text NOT NULL CHECK (length(btrim(reason_code)) > 0),
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  CHECK (outstanding_amount <= principal_amount),
  FOREIGN KEY (facility_id, currency, amount_scale)
    REFERENCES liquidity.bridge_facilities (id, currency, amount_scale)
);

CREATE INDEX bridge_tranches_facility_id_idx ON liquidity.bridge_tranches (facility_id);
CREATE INDEX bridge_tranches_pool_id_idx ON liquidity.bridge_tranches (pool_id);

CREATE TABLE liquidity.slip_events (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  allocation_id uuid NOT NULL,
  pool_id uuid NOT NULL,
  quota_id uuid NOT NULL,
  from_period integer NOT NULL CHECK (from_period > 0),
  to_period integer NOT NULL CHECK (to_period > from_period),
  slipped_amount numeric(38, 0) NOT NULL CHECK (slipped_amount >= 0),
  currency char(3) NOT NULL CHECK (currency ~ '^[A-Z]{3}$'),
  amount_scale smallint NOT NULL CHECK (amount_scale BETWEEN 0 AND 9),
  reason_code text NOT NULL CHECK (length(btrim(reason_code)) > 0),
  policy_version text NOT NULL CHECK (length(btrim(policy_version)) > 0),
  created_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX slip_events_allocation_id_idx ON liquidity.slip_events (allocation_id);
