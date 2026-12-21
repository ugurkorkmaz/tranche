-- +goose Up
CREATE TABLE ledger.accounts (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  code text NOT NULL UNIQUE CHECK (code ~ '^[a-z][a-z0-9_]*$'),
  name text NOT NULL CHECK (length(btrim(name)) > 0),
  account_type text NOT NULL CHECK (account_type IN ('asset', 'liability', 'equity', 'revenue', 'expense')),
  normal_balance text NOT NULL CHECK (normal_balance IN ('debit', 'credit')),
  is_system boolean NOT NULL DEFAULT false,
  created_at timestamptz NOT NULL DEFAULT now()
);

INSERT INTO ledger.accounts (code, name, account_type, normal_balance, is_system) VALUES
  ('pool_cash', 'Pool cash', 'asset', 'debit', true),
  ('org_fee_receivable', 'Organization fee receivable', 'asset', 'debit', true),
  ('org_fee_revenue', 'Organization fee revenue', 'revenue', 'credit', true),
  ('reserve_buffer', 'Reserve buffer', 'asset', 'debit', true),
  ('bridge_payable', 'Bridge payable', 'liability', 'credit', true),
  ('bridge_clearing', 'Bridge clearing', 'asset', 'debit', true),
  ('bridge_fee_expense', 'Bridge fee expense', 'expense', 'debit', true),
  ('escrow_collateral', 'Escrow collateral', 'asset', 'debit', true),
  ('exit_settlement', 'Exit settlement', 'asset', 'debit', true);

CREATE TABLE ledger.idempotency_keys (
  scope text NOT NULL CHECK (length(btrim(scope)) > 0),
  idempotency_key text NOT NULL CHECK (length(btrim(idempotency_key)) > 0),
  request_hash bytea NOT NULL CHECK (octet_length(request_hash) > 0),
  response_status smallint CHECK (response_status BETWEEN 100 AND 599),
  response_body jsonb,
  completed_at timestamptz,
  created_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (scope, idempotency_key),
  CHECK (completed_at IS NULL OR response_status IS NOT NULL)
);

CREATE TABLE ledger.transactions (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  idempotency_scope text NOT NULL,
  idempotency_key text NOT NULL,
  reference text,
  description text NOT NULL CHECK (length(btrim(description)) > 0),
  currency char(3) NOT NULL CHECK (currency ~ '^[A-Z]{3}$'),
  amount_scale smallint NOT NULL CHECK (amount_scale BETWEEN 0 AND 9),
  policy_version text,
  reason_code text NOT NULL CHECK (length(btrim(reason_code)) > 0),
  occurred_at timestamptz NOT NULL DEFAULT now(),
  created_at timestamptz NOT NULL DEFAULT now(),
  UNIQUE (idempotency_scope, idempotency_key),
  UNIQUE (id, currency, amount_scale),
  FOREIGN KEY (idempotency_scope, idempotency_key)
    REFERENCES ledger.idempotency_keys (scope, idempotency_key)
);

CREATE TABLE ledger.entries (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  transaction_id uuid NOT NULL,
  account_id uuid NOT NULL REFERENCES ledger.accounts (id),
  entry_no integer NOT NULL CHECK (entry_no > 0),
  debit numeric(38, 0) NOT NULL DEFAULT 0 CHECK (debit >= 0),
  credit numeric(38, 0) NOT NULL DEFAULT 0 CHECK (credit >= 0),
  currency char(3) NOT NULL CHECK (currency ~ '^[A-Z]{3}$'),
  amount_scale smallint NOT NULL CHECK (amount_scale BETWEEN 0 AND 9),
  created_at timestamptz NOT NULL DEFAULT now(),
  CHECK ((debit > 0) <> (credit > 0)),
  UNIQUE (transaction_id, entry_no),
  FOREIGN KEY (transaction_id, currency, amount_scale)
    REFERENCES ledger.transactions (id, currency, amount_scale)
);

CREATE INDEX entries_account_id_idx ON ledger.entries (account_id);

-- +goose StatementBegin
CREATE FUNCTION ledger.assert_transaction_balanced() RETURNS trigger
LANGUAGE plpgsql
SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
  debit_total numeric(38, 0);
  credit_total numeric(38, 0);
BEGIN
  SELECT COALESCE(SUM(debit), 0), COALESCE(SUM(credit), 0)
    INTO debit_total, credit_total
    FROM ledger.entries
   WHERE transaction_id = NEW.transaction_id;

  IF debit_total = 0 OR debit_total <> credit_total THEN
    RAISE EXCEPTION 'ledger transaction % is not balanced', NEW.transaction_id
      USING ERRCODE = '23514';
  END IF;

  RETURN NULL;
END;
$$;
-- +goose StatementEnd

CREATE CONSTRAINT TRIGGER entries_balanced
AFTER INSERT ON ledger.entries
DEFERRABLE INITIALLY DEFERRED
FOR EACH ROW
EXECUTE FUNCTION ledger.assert_transaction_balanced();

-- +goose StatementBegin
CREATE FUNCTION ledger.reject_journal_change() RETURNS trigger
LANGUAGE plpgsql
SET search_path = pg_catalog, pg_temp
AS $$
BEGIN
  RAISE EXCEPTION 'ledger journal rows are immutable; use a reversing entry'
    USING ERRCODE = '55000';
END;
$$;
-- +goose StatementEnd

CREATE TRIGGER transactions_immutable
BEFORE UPDATE OR DELETE ON ledger.transactions
FOR EACH ROW
EXECUTE FUNCTION ledger.reject_journal_change();

CREATE TRIGGER entries_immutable
BEFORE UPDATE OR DELETE ON ledger.entries
FOR EACH ROW
EXECUTE FUNCTION ledger.reject_journal_change();

CREATE TABLE ledger.snapshots (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  as_of timestamptz NOT NULL,
  last_transaction_id uuid REFERENCES ledger.transactions (id),
  payload jsonb NOT NULL,
  checksum bytea NOT NULL CHECK (octet_length(checksum) > 0),
  created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TRIGGER snapshots_immutable
BEFORE UPDATE OR DELETE ON ledger.snapshots
FOR EACH ROW
EXECUTE FUNCTION ledger.reject_journal_change();
