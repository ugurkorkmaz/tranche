-- +goose Up
ALTER TABLE pool.campaigns
  ADD COLUMN participation_fee_fixed numeric(38, 0) NOT NULL DEFAULT 0
    CHECK (participation_fee_fixed >= 0),
  ADD COLUMN participation_fee_bps integer NOT NULL DEFAULT 0
    CHECK (participation_fee_bps BETWEEN 0 AND 10000);

ALTER TABLE pool.quotas
  ADD COLUMN participation_fee_fixed numeric(38, 0) NOT NULL DEFAULT 0
    CHECK (participation_fee_fixed >= 0),
  ADD COLUMN participation_fee_bps integer NOT NULL DEFAULT 0
    CHECK (participation_fee_bps BETWEEN 0 AND 10000),
  ADD COLUMN participation_fee_total numeric(38, 0) NOT NULL DEFAULT 0
    CHECK (participation_fee_total >= 0),
  ADD COLUMN fee_paid_amount numeric(38, 0) NOT NULL DEFAULT 0
    CHECK (fee_paid_amount >= 0),
  ADD CONSTRAINT quotas_fee_paid_within_total
    CHECK (fee_paid_amount <= participation_fee_total);

ALTER TABLE pool.schedules
  ADD COLUMN fee_amount numeric(38, 0) NOT NULL DEFAULT 0
    CHECK (fee_amount >= 0);

ALTER TABLE pool.payments
  ADD COLUMN fee_amount numeric(38, 0) NOT NULL DEFAULT 0
    CHECK (fee_amount >= 0);

-- +goose Down
ALTER TABLE pool.payments DROP COLUMN IF EXISTS fee_amount;
ALTER TABLE pool.schedules DROP COLUMN IF EXISTS fee_amount;
ALTER TABLE pool.quotas
  DROP CONSTRAINT IF EXISTS quotas_fee_paid_within_total,
  DROP COLUMN IF EXISTS fee_paid_amount,
  DROP COLUMN IF EXISTS participation_fee_total,
  DROP COLUMN IF EXISTS participation_fee_bps,
  DROP COLUMN IF EXISTS participation_fee_fixed;
ALTER TABLE pool.campaigns
  DROP COLUMN IF EXISTS participation_fee_bps,
  DROP COLUMN IF EXISTS participation_fee_fixed;
