-- +goose Up
ALTER TABLE collateral.defaults
  ADD CONSTRAINT defaults_resolved_at_check CHECK (
    (state = 'RESOLVED') = (resolved_at IS NOT NULL)
  );

CREATE UNIQUE INDEX defaults_open_quota_idx
  ON collateral.defaults (quota_id)
  WHERE state <> 'RESOLVED';
