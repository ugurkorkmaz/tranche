-- +goose Up
ALTER TABLE collateral.liens
  ADD CONSTRAINT liens_released_at_check CHECK (
    (status = 'RELEASED') = (released_at IS NOT NULL)
  );

CREATE UNIQUE INDEX liens_active_priority_idx
  ON collateral.liens (collateral_id, priority)
  WHERE status = 'ACTIVE';

CREATE INDEX liens_pool_id_idx ON collateral.liens (pool_id);
