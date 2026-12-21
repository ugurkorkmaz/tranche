-- +goose Up
ALTER TABLE pool.exits
  ADD COLUMN installment_trigger text,
  ADD COLUMN max_months integer,
  ADD COLUMN paid_amount numeric(38, 0) NOT NULL DEFAULT 0;

ALTER TABLE pool.exits
  ADD CONSTRAINT exits_id_currency_scale_key UNIQUE (id, currency, amount_scale),
  ADD CONSTRAINT exits_installment_trigger_check CHECK (
    (settlement_mode = 'LUMP_SUM' AND installment_trigger IS NULL)
    OR (
      settlement_mode = 'INSTALLMENTS'
      AND installment_trigger IN ('FIXED_DATE', 'LIQUIDITY_TRIGGERED', 'HYBRID')
    )
  ),
  ADD CONSTRAINT exits_max_months_check CHECK (max_months IS NULL OR max_months > 0),
  ADD CONSTRAINT exits_paid_amount_check CHECK (
    paid_amount >= 0 AND paid_amount <= settlement_amount
  ),
  ADD CONSTRAINT exits_principal_split_check CHECK (
    withheld_amount + settlement_amount = principal_base
  );

CREATE TABLE pool.exit_installments (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  exit_id uuid NOT NULL,
  installment_no integer NOT NULL CHECK (installment_no > 0),
  amount numeric(38, 0) NOT NULL CHECK (amount > 0),
  currency char(3) NOT NULL CHECK (currency ~ '^[A-Z]{3}$'),
  amount_scale smallint NOT NULL CHECK (amount_scale BETWEEN 0 AND 9),
  due_on date,
  status text NOT NULL DEFAULT 'PLANNED' CHECK (
    status IN ('PLANNED', 'DUE', 'PAID', 'CANCELLED')
  ),
  paid_at timestamptz,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  UNIQUE (exit_id, installment_no),
  CHECK (status <> 'PAID' OR paid_at IS NOT NULL),
  FOREIGN KEY (exit_id, currency, amount_scale)
    REFERENCES pool.exits (id, currency, amount_scale)
);

CREATE INDEX exit_installments_exit_id_idx ON pool.exit_installments (exit_id);

-- +goose StatementBegin
CREATE FUNCTION pool.assert_exit_total(target_exit_id uuid) RETURNS void
LANGUAGE plpgsql
SECURITY DEFINER
SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
  v_mode text;
  v_expected numeric(38, 0);
  v_total numeric(38, 0);
  v_count integer;
BEGIN
  SELECT settlement_mode, settlement_amount
    INTO v_mode, v_expected
    FROM pool.exits
   WHERE id = target_exit_id;
  IF NOT FOUND THEN
    RETURN;
  END IF;

  SELECT COALESCE(SUM(amount), 0), COUNT(*)
    INTO v_total, v_count
    FROM pool.exit_installments
   WHERE exit_id = target_exit_id;

  IF v_mode = 'INSTALLMENTS' THEN
    IF v_count = 0 OR v_total <> v_expected THEN
      RAISE EXCEPTION 'exit % installment total % does not equal settlement amount %',
        target_exit_id, v_total, v_expected
        USING ERRCODE = '23514';
    END IF;
  ELSIF v_count <> 0 THEN
    RAISE EXCEPTION 'lump-sum exit % must not have installments', target_exit_id
      USING ERRCODE = '23514';
  END IF;
END;
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE FUNCTION pool.check_exit_installments() RETURNS trigger
LANGUAGE plpgsql
SECURITY DEFINER
SET search_path = pg_catalog, pg_temp
AS $$
BEGIN
  IF TG_TABLE_NAME = 'exits' THEN
    PERFORM pool.assert_exit_total(NEW.id);
    RETURN NULL;
  END IF;

  IF TG_OP IN ('UPDATE', 'DELETE') THEN
    PERFORM pool.assert_exit_total(OLD.exit_id);
  END IF;
  IF TG_OP IN ('INSERT', 'UPDATE') THEN
    PERFORM pool.assert_exit_total(NEW.exit_id);
  END IF;
  RETURN NULL;
END;
$$;
-- +goose StatementEnd

CREATE CONSTRAINT TRIGGER exits_installment_total_check
AFTER INSERT OR UPDATE ON pool.exits
DEFERRABLE INITIALLY DEFERRED
FOR EACH ROW
EXECUTE FUNCTION pool.check_exit_installments();

CREATE CONSTRAINT TRIGGER exit_installments_total_check
AFTER INSERT OR UPDATE OR DELETE ON pool.exit_installments
DEFERRABLE INITIALLY DEFERRED
FOR EACH ROW
EXECUTE FUNCTION pool.check_exit_installments();

REVOKE ALL ON pool.exit_installments FROM PUBLIC;
REVOKE ALL ON FUNCTION pool.assert_exit_total(uuid) FROM PUBLIC;
REVOKE ALL ON FUNCTION pool.check_exit_installments() FROM PUBLIC;
GRANT SELECT, INSERT, UPDATE ON pool.exit_installments TO tranche_pool;
GRANT EXECUTE ON FUNCTION pool.assert_exit_total(uuid) TO tranche_pool;
GRANT EXECUTE ON FUNCTION pool.check_exit_installments() TO tranche_pool;
