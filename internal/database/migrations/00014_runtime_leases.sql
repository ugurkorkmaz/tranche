-- +goose Up
ALTER TABLE runtime.outbox_events
  ADD COLUMN claimed_by text,
  ADD COLUMN claimed_until timestamptz,
  ADD COLUMN last_attempt_at timestamptz;

ALTER TABLE runtime.outbox_events
  ADD CONSTRAINT outbox_events_claim_pair_check CHECK (
    (claimed_by IS NULL) = (claimed_until IS NULL)
  ),
  ADD CONSTRAINT outbox_events_claimed_by_check CHECK (
    claimed_by IS NULL OR length(btrim(claimed_by)) > 0
  );

CREATE INDEX outbox_events_claim_idx
  ON runtime.outbox_events (claimed_until)
  WHERE status = 'PENDING';

CREATE TABLE runtime.leases (
  lease_key text PRIMARY KEY CHECK (length(btrim(lease_key)) > 0),
  owner text NOT NULL CHECK (length(btrim(owner)) > 0),
  expires_at timestamptz NOT NULL,
  updated_at timestamptz NOT NULL DEFAULT now()
);

REVOKE ALL ON runtime.leases FROM PUBLIC;
GRANT SELECT, INSERT, UPDATE ON runtime.leases TO tranche_runtime;
