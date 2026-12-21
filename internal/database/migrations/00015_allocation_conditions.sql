-- +goose Up
ALTER TABLE pool.allocations
  ADD COLUMN conditions jsonb NOT NULL DEFAULT '[]'::jsonb
  CHECK (jsonb_typeof(conditions) = 'array');
