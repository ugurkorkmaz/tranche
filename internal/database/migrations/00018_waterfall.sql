-- +goose Up
ALTER TABLE pool.allocations
  ADD COLUMN cash_amount numeric(38, 0) NOT NULL DEFAULT 0 CHECK (cash_amount >= 0);

ALTER TABLE pool.allocations
  DROP CONSTRAINT allocations_check,
  ADD CONSTRAINT allocations_funding_mix_check CHECK (
    cash_amount + reserve_amount + bridge_amount + slipped_amount + hold_amount = amount
  );

CREATE INDEX allocations_pool_period_state_idx
  ON pool.allocations (pool_id, period, state);

ALTER TABLE liquidity.bridge_tranches
  ADD COLUMN fee_amount numeric(38, 0) NOT NULL DEFAULT 0 CHECK (fee_amount >= 0),
  ADD COLUMN fee_paid numeric(38, 0) NOT NULL DEFAULT 0 CHECK (fee_paid >= 0),
  ADD CONSTRAINT bridge_tranches_fee_limit_check CHECK (fee_paid <= fee_amount);
