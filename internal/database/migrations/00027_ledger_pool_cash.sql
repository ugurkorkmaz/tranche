-- +goose Up
-- Ledger-authoritative pool cash: server-assigned (pool, period) journal
-- attribution, per-pool period state, and the opening-balance equity account.
INSERT INTO ledger.accounts (code, name, account_type, normal_balance, is_system)
VALUES
  ('opening_balance_equity', 'Opening balance equity', 'equity', 'credit', true),
  ('pool_retained_surplus', 'Pool retained surplus', 'equity', 'credit', true);

CREATE TABLE ledger.pool_ledgers (
  pool_id uuid PRIMARY KEY,
  currency char(3) NOT NULL CHECK (currency ~ '^[A-Z]{3}$'),
  amount_scale smallint NOT NULL CHECK (amount_scale BETWEEN 0 AND 9),
  open_period integer NOT NULL DEFAULT 1 CHECK (open_period > 0),
  baseline_transaction_id uuid REFERENCES ledger.transactions (id),
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE ledger.transaction_attributions (
  transaction_id uuid PRIMARY KEY REFERENCES ledger.transactions (id),
  pool_id uuid NOT NULL,
  period integer NOT NULL CHECK (period > 0),
  kind text NOT NULL CHECK (kind IN (
    'BASELINE',
    'QUOTA_PAYMENT',
    'EARLY_EXIT',
    'BRIDGE_DRAW',
    'BRIDGE_REPAYMENT',
    'BRIDGE_FEE',
    'ALLOCATION_PAYOUT',
    'RESERVE_USE',
    'RESERVE_REFILL'
  )),
  created_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX transaction_attributions_pool_period_idx
  ON ledger.transaction_attributions (pool_id, period);

CREATE TRIGGER transaction_attributions_immutable
BEFORE UPDATE OR DELETE ON ledger.transaction_attributions
FOR EACH ROW
EXECUTE FUNCTION ledger.reject_journal_change();

REVOKE ALL ON ledger.pool_ledgers, ledger.transaction_attributions FROM PUBLIC;
GRANT SELECT, INSERT, UPDATE ON ledger.pool_ledgers TO tranche_ledger;
GRANT SELECT, INSERT ON ledger.transaction_attributions TO tranche_ledger;

-- +goose Down
DROP TRIGGER IF EXISTS transaction_attributions_immutable ON ledger.transaction_attributions;
DROP TABLE IF EXISTS ledger.transaction_attributions;
DROP TABLE IF EXISTS ledger.pool_ledgers;
DELETE FROM ledger.accounts
WHERE code IN ('opening_balance_equity', 'pool_retained_surplus');
