-- +goose Up
CREATE UNIQUE INDEX transfers_open_quota_idx
  ON pool.transfers (quota_id)
  WHERE state IN ('REQUESTED', 'COLLATERAL_VERIFIED', 'APPROVED');

ALTER TABLE pool.transfers
  ADD CONSTRAINT transfers_completed_at_check CHECK (
    (state = 'COMPLETED') = (completed_at IS NOT NULL)
  );
