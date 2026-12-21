-- +goose Up
-- +goose StatementBegin
DO $$
DECLARE
  db_name text := current_database();
BEGIN
  EXECUTE format('REVOKE ALL ON DATABASE %I FROM PUBLIC', db_name);
  EXECUTE format(
    'GRANT CONNECT ON DATABASE %I TO tranche_ledger, tranche_pool, tranche_liquidity, tranche_collateral, tranche_policy, tranche_runtime',
    db_name
  );
END
$$;
-- +goose StatementEnd

REVOKE ALL ON SCHEMA public, ledger, pool, liquidity, collateral, policy, runtime FROM PUBLIC;

GRANT USAGE ON SCHEMA ledger TO tranche_ledger;
GRANT USAGE ON SCHEMA pool TO tranche_pool;
GRANT USAGE ON SCHEMA liquidity TO tranche_liquidity;
GRANT USAGE ON SCHEMA collateral TO tranche_collateral;
GRANT USAGE ON SCHEMA policy TO tranche_policy;
GRANT USAGE ON SCHEMA runtime TO tranche_runtime;

REVOKE ALL ON ALL TABLES IN SCHEMA ledger FROM PUBLIC;
REVOKE ALL ON ALL SEQUENCES IN SCHEMA ledger FROM PUBLIC;
REVOKE ALL ON ALL ROUTINES IN SCHEMA ledger FROM PUBLIC;

REVOKE ALL ON ALL TABLES IN SCHEMA pool FROM PUBLIC;
REVOKE ALL ON ALL SEQUENCES IN SCHEMA pool FROM PUBLIC;
REVOKE ALL ON ALL ROUTINES IN SCHEMA pool FROM PUBLIC;

REVOKE ALL ON ALL TABLES IN SCHEMA liquidity FROM PUBLIC;
REVOKE ALL ON ALL SEQUENCES IN SCHEMA liquidity FROM PUBLIC;
REVOKE ALL ON ALL ROUTINES IN SCHEMA liquidity FROM PUBLIC;

REVOKE ALL ON ALL TABLES IN SCHEMA collateral FROM PUBLIC;
REVOKE ALL ON ALL SEQUENCES IN SCHEMA collateral FROM PUBLIC;
REVOKE ALL ON ALL ROUTINES IN SCHEMA collateral FROM PUBLIC;

REVOKE ALL ON ALL TABLES IN SCHEMA policy FROM PUBLIC;
REVOKE ALL ON ALL SEQUENCES IN SCHEMA policy FROM PUBLIC;
REVOKE ALL ON ALL ROUTINES IN SCHEMA policy FROM PUBLIC;

REVOKE ALL ON ALL TABLES IN SCHEMA runtime FROM PUBLIC;
REVOKE ALL ON ALL SEQUENCES IN SCHEMA runtime FROM PUBLIC;
REVOKE ALL ON ALL ROUTINES IN SCHEMA runtime FROM PUBLIC;

-- Ledger rows are append-only. Mistakes are fixed with reversing entries.
GRANT SELECT, INSERT ON
  ledger.accounts,
  ledger.idempotency_keys,
  ledger.transactions,
  ledger.entries,
  ledger.snapshots
TO tranche_ledger;
GRANT EXECUTE ON FUNCTION ledger.assert_transaction_balanced() TO tranche_ledger;
GRANT EXECUTE ON FUNCTION ledger.reject_journal_change() TO tranche_ledger;

-- Pool history rows are insert-only; operational rows can change state.
GRANT SELECT, INSERT, UPDATE ON
  pool.pools,
  pool.quotas,
  pool.schedules,
  pool.allocations,
  pool.exits,
  pool.transfers
TO tranche_pool;
GRANT SELECT, INSERT ON pool.revisions TO tranche_pool;
GRANT EXECUTE ON FUNCTION pool.reject_revision_change() TO tranche_pool;

GRANT SELECT, INSERT, UPDATE ON
  liquidity.reserves,
  liquidity.bridge_facilities,
  liquidity.bridge_tranches
TO tranche_liquidity;
GRANT SELECT, INSERT ON liquidity.slip_events TO tranche_liquidity;

GRANT SELECT, INSERT, UPDATE ON
  collateral.collaterals,
  collateral.liens,
  collateral.defaults,
  collateral.actions
TO tranche_collateral;
GRANT SELECT, INSERT ON collateral.valuations TO tranche_collateral;
GRANT EXECUTE ON FUNCTION collateral.reject_valuation_change() TO tranche_collateral;

GRANT SELECT, INSERT, UPDATE ON
  policy.policies,
  policy.policy_versions
TO tranche_policy;
GRANT SELECT, INSERT ON policy.eval_traces TO tranche_policy;
GRANT EXECUTE ON FUNCTION policy.reject_trace_change() TO tranche_policy;

GRANT SELECT, INSERT, UPDATE ON
  runtime.virtual_clock,
  runtime.outbox_events,
  runtime.branches,
  runtime.sim_runs
TO tranche_runtime;
GRANT SELECT, INSERT ON runtime.audit_logs TO tranche_runtime;
GRANT USAGE, SELECT ON ALL SEQUENCES IN SCHEMA runtime TO tranche_runtime;
GRANT EXECUTE ON FUNCTION runtime.reject_audit_change() TO tranche_runtime;
