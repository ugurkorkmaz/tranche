-- +goose Up
-- One reversal per original transaction, enforced by the database without
-- mutating immutable ledger rows. Legacy reversals are linked only when their
-- idempotency scope identifies a reversal and their reference is exactly the
-- canonical "reversal:<original UUID>" form. Custom-reference legacy reversals
-- abort the migration for manual reconciliation.
CREATE TABLE ledger.reversal_links (
  original_transaction_id uuid PRIMARY KEY REFERENCES ledger.transactions (id),
  reversal_transaction_id uuid NOT NULL UNIQUE REFERENCES ledger.transactions (id),
  created_at timestamptz NOT NULL DEFAULT now(),
  CHECK (original_transaction_id <> reversal_transaction_id)
);

REVOKE ALL ON ledger.reversal_links FROM PUBLIC;
GRANT SELECT, INSERT ON ledger.reversal_links TO tranche_ledger;

-- Hold writers out while legacy links are validated and inserted.
LOCK TABLE ledger.transactions IN SHARE ROW EXCLUSIVE MODE;

-- +goose StatementBegin
DO $$
DECLARE
  bad record;
BEGIN
  SELECT t.id::text AS id, COALESCE(t.reference, '<null>') AS reference
    INTO bad
    FROM ledger.transactions t
   WHERE t.idempotency_scope = 'ledger.reverse_transaction'
     AND (
       t.reference IS NULL
       OR t.reference !~ '^reversal:[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$'
     )
   ORDER BY t.id
   LIMIT 1;
  IF FOUND THEN
    RAISE EXCEPTION
      'ledger reversal migration: legacy reversal transaction % has custom or noncanonical reference %; manual reconciliation is required before reversal links can be created',
      bad.id, bad.reference;
  END IF;

  SELECT t.id::text AS id, t.reference
    INTO bad
    FROM ledger.transactions t
   WHERE t.idempotency_scope = 'ledger.reverse_transaction'
     AND t.reference ~ '^reversal:[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$'
     AND t.id = substring(t.reference FROM 10)::uuid
   LIMIT 1;
  IF FOUND THEN
    RAISE EXCEPTION
      'ledger reversal backfill: transaction % has canonical reversal reference % pointing to itself',
      bad.id, bad.reference;
  END IF;

  SELECT t.id::text AS id, t.reference
    INTO bad
    FROM ledger.transactions t
   WHERE t.idempotency_scope = 'ledger.reverse_transaction'
     AND t.reference ~ '^reversal:[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$'
     AND NOT EXISTS (
       SELECT 1
         FROM ledger.transactions original
        WHERE original.id = substring(t.reference FROM 10)::uuid
     )
   LIMIT 1;
  IF FOUND THEN
    RAISE EXCEPTION
      'ledger reversal backfill: transaction % has canonical reversal reference % with no matching original transaction',
      bad.id, bad.reference;
  END IF;

  SELECT substring(t.reference FROM 10) AS original_id,
         count(*) AS link_count,
         string_agg(t.id::text, ', ' ORDER BY t.id::text) AS reversal_ids
    INTO bad
    FROM ledger.transactions t
   WHERE t.idempotency_scope = 'ledger.reverse_transaction'
     AND t.reference ~ '^reversal:[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$'
   GROUP BY substring(t.reference FROM 10)
  HAVING count(*) > 1
   LIMIT 1;
  IF FOUND THEN
    RAISE EXCEPTION
      'ledger reversal backfill: duplicate legacy reversals for original transaction %: %',
      bad.original_id, bad.reversal_ids;
  END IF;

  INSERT INTO ledger.reversal_links (original_transaction_id, reversal_transaction_id)
  SELECT substring(t.reference FROM 10)::uuid, t.id
    FROM ledger.transactions t
   WHERE t.idempotency_scope = 'ledger.reverse_transaction'
     AND t.reference ~ '^reversal:[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$';
END
$$;
-- +goose StatementEnd

-- +goose Down
DROP TABLE IF EXISTS ledger.reversal_links;
