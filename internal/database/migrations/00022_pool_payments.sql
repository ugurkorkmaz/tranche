-- +goose Up
INSERT INTO ledger.accounts (code, name, account_type, normal_balance, is_system)
VALUES ('participant_savings', 'Participant savings liability', 'liability', 'credit', true);

CREATE TABLE pool.payments (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  quota_id uuid NOT NULL,
  schedule_id uuid NOT NULL,
  period_no integer NOT NULL CHECK (period_no > 0),
  amount numeric(38, 0) NOT NULL CHECK (amount > 0),
  currency char(3) NOT NULL CHECK (currency ~ '^[A-Z]{3}$'),
  amount_scale smallint NOT NULL CHECK (amount_scale BETWEEN 0 AND 9),
  paid_at timestamptz NOT NULL,
  policy_version text NOT NULL CHECK (length(btrim(policy_version)) > 0),
  reason_code text NOT NULL CHECK (length(btrim(reason_code)) > 0),
  reference text,
  ledger_transaction_id uuid NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  UNIQUE (quota_id, period_no),
  UNIQUE (schedule_id),
  FOREIGN KEY (quota_id, currency, amount_scale)
    REFERENCES pool.quotas (id, currency, amount_scale),
  FOREIGN KEY (schedule_id) REFERENCES pool.schedules (id)
);

CREATE INDEX payments_quota_id_idx ON pool.payments (quota_id, period_no);

-- +goose StatementBegin
CREATE FUNCTION pool.reject_payment_change() RETURNS trigger
LANGUAGE plpgsql
SECURITY DEFINER
SET search_path = pg_catalog, pg_temp
AS $$
BEGIN
  RAISE EXCEPTION 'pool payments are immutable; fix ledger mistakes with a reversing entry'
    USING ERRCODE = '55000';
END;
$$;
-- +goose StatementEnd

CREATE TRIGGER payments_immutable
BEFORE UPDATE OR DELETE ON pool.payments
FOR EACH ROW
EXECUTE FUNCTION pool.reject_payment_change();

REVOKE ALL ON pool.payments FROM PUBLIC;
REVOKE ALL ON FUNCTION pool.reject_payment_change() FROM PUBLIC;
GRANT SELECT, INSERT ON pool.payments TO tranche_pool;
GRANT EXECUTE ON FUNCTION pool.reject_payment_change() TO tranche_pool;
