-- +goose Up
ALTER TABLE liquidity.bridge_tranches
  ADD CONSTRAINT bridge_tranches_lifecycle_check CHECK (
    (state = 'AVAILABLE' AND opened_at IS NULL AND repaid_at IS NULL AND outstanding_amount = 0)
    OR (state = 'DRAWN' AND opened_at IS NOT NULL AND repaid_at IS NULL AND outstanding_amount = principal_amount)
    OR (
      state = 'PARTIALLY_REPAID'
      AND opened_at IS NOT NULL
      AND repaid_at IS NULL
      AND outstanding_amount > 0
      AND outstanding_amount < principal_amount
    )
    OR (state = 'REPAID' AND opened_at IS NOT NULL AND repaid_at IS NOT NULL AND outstanding_amount = 0)
    OR (state = 'CAPPED_REJECTED' AND repaid_at IS NULL)
    OR (state = 'OVERDUE_ESCALATED' AND opened_at IS NOT NULL AND repaid_at IS NULL)
  );

CREATE INDEX bridge_tranches_facility_state_idx
  ON liquidity.bridge_tranches (facility_id, state);

-- +goose StatementBegin
CREATE FUNCTION liquidity.reject_slip_change() RETURNS trigger
LANGUAGE plpgsql
SECURITY DEFINER
SET search_path = pg_catalog, pg_temp
AS $$
BEGIN
  RAISE EXCEPTION 'liquidity slip events are immutable; record a new slip event'
    USING ERRCODE = '55000';
END;
$$;
-- +goose StatementEnd

CREATE TRIGGER slip_events_immutable
BEFORE UPDATE OR DELETE ON liquidity.slip_events
FOR EACH ROW
EXECUTE FUNCTION liquidity.reject_slip_change();

REVOKE ALL ON FUNCTION liquidity.reject_slip_change() FROM PUBLIC;
GRANT EXECUTE ON FUNCTION liquidity.reject_slip_change() TO tranche_liquidity;
