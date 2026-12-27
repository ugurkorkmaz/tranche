-- +goose Up
-- The simulator feature was removed. Permanently drop persisted simulation
-- runs and their existing rows per explicit data-loss authorization.
DROP TABLE IF EXISTS runtime.sim_runs;

-- +goose Down
-- Irreversible: simulation run data was intentionally deleted.
SELECT 1;
