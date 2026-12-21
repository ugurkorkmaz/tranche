# Database

`tranche` uses one PostgreSQL 17 database with one schema per module. No schema
name ends with `_schema`. Modules talk through Go interfaces, not through
cross-schema SQL or joins.

## Schemas and roles

| Schema | Capability role | Core tables |
| --- | --- | --- |
| `ledger` | `tranche_ledger` | `accounts`, `transactions`, `entries`, `idempotency_keys`, `snapshots` |
| `pool` | `tranche_pool` | `pools`, `quotas`, `schedules`, `allocations`, `revisions`, `draws`, `draw_entries`, `exits`, `exit_installments`, `transfers` |
| `liquidity` | `tranche_liquidity` | `reserves`, `bridge_facilities`, `bridge_tranches`, `slip_events` |
| `collateral` | `tranche_collateral` | `collaterals`, `liens`, `valuations`, `defaults`, `actions` |
| `policy` | `tranche_policy` | `policies`, `policy_versions`, `eval_traces` |
| `runtime` | `tranche_runtime` | `virtual_clock`, `outbox_events`, `audit_logs`, `branches`, `sim_runs` |

The migration creates one `NOLOGIN` capability role per module. Each role:

- has `USAGE` on its own schema and no access to other module schemas
- has `SELECT` and `INSERT` on its own tables
- has `UPDATE` only on tables whose rows change state, not on append-only tables
- has no `DELETE`, `TRUNCATE`, `REFERENCES`, or `TRIGGER` table privileges
- can connect to the database, but cannot create schemas or temporary tables

`tranche_ledger` can also update only the response columns of
`ledger.idempotency_keys` (`response_status`, `response_body`, and
`completed_at`) and only once per key.

`PUBLIC` has no privileges on the module schemas, tables, functions, or the
`public` schema. The `public` schema only holds Goose migration history and is
not available to module roles.

Append-only tables have `SELECT` and `INSERT` grants only. These tables also
have triggers that reject `UPDATE` and `DELETE`:

- `ledger.transactions`, `ledger.entries`, and `ledger.snapshots`
- `pool.revisions`, `pool.draws`, and `pool.draw_entries`
- `liquidity.slip_events`
- `collateral.valuations`
- `policy.eval_traces`
- `runtime.audit_logs`

Integrity trigger functions run as the table owner with a fixed `search_path`,
so deferred checks still work when the coordinator commits under another module
role.

`ledger.accounts` is seeded with the chart of accounts from RFC-0001 Section 6.
The ledger also has a deferred constraint trigger that rejects a transaction
unless its debits equal its credits.

`pool.draws` and `pool.draw_entries` store the seed, algorithm, ordered candidate
list, and selected ranks for lottery deliveries. `pool.allocations.draw_entry_id`
links a lottery allocation to its selected entry.

`pool.exits` requires `withheld_amount + settlement_amount = principal_base`.
Installment exits keep rows in `pool.exit_installments` whose amounts must sum to
`settlement_amount`; lump-sum exits must not have installment rows. Deferred
triggers check these rules at commit.

## Migrations

Migrations are forward-only and run with [Goose](https://github.com/pressly/goose).
The SQL files live in `internal/database/migrations/` and are embedded in the
binary. The test suite proves that they apply cleanly from an empty database and
that a second run is a no-op.

Start the local database and run migrations with a database owner or admin
connection:

```sh
make db-up
make migrate
```

`make migrate` uses `TRANCHE_MIGRATION_DATABASE_URL` when it is set. Otherwise
it uses `MIGRATION_DATABASE_URL`, which defaults to
`postgres://postgres:postgres@localhost:5432/tranche?sslmode=disable`.

The first run also needs `CREATEROLE` to create the capability roles. If a role
already exists, the migration keeps it. In local and CI setups the migration
user is a superuser.

Do not edit a migration that has been applied. Add a new numbered file instead.
To undo a change, write a new forward migration.

## App connections

Do not connect the app as the migration user. Create one coordinator login role.
It has no direct module privileges; it can switch to each module capability role
inside a transaction:

```sql
CREATE ROLE tranche_app LOGIN NOINHERIT PASSWORD 'replace-me';
GRANT CONNECT ON DATABASE tranche TO tranche_app;
GRANT tranche_ledger, tranche_pool, tranche_liquidity, tranche_collateral, tranche_policy, tranche_runtime
  TO tranche_app WITH INHERIT FALSE, SET TRUE;
```

The migration revokes database `CONNECT` from `PUBLIC`, so grant it explicitly
to the login role. Every login that connects to the database needs `CONNECT`.

Use `database.WithTx` for every command that touches one or more modules:

```go
err := database.WithTx(ctx, pool, func(tx *database.Tx) error {
	ledgerTx, err := tx.Scoped(database.Ledger)
	if err != nil {
		return err
	}
	poolTx, err := tx.Scoped(database.Pool)
	if err != nil {
		return err
	}

	if _, err := poolTx.Exec(ctx, `UPDATE quotas SET paid_amount = paid_amount + 100 WHERE id = $1`, quotaID); err != nil {
		return err
	}
	return ledger.CompleteIdempotency(ctx, ledgerTx, scope, key, 200, body)
})
```

`WithTx` starts the transaction and commits or rolls back. Every scoped handle
runs `SET LOCAL ROLE` and sets a transaction-local `search_path` before its
statements. Commit or rollback resets both settings, so a pooled connection never
leaks module context. Never set `search_path` at the session level. Modules never
open or commit their own transactions when called by a use case.

`WithModuleTx` is a short wrapper for tools and tests that touch one module.

Cross-schema identifiers are stored as plain UUIDs with no foreign key. Read
another module's data through its Go interface, not with SQL.

## Idempotency

`ledger.idempotency_keys` is the idempotency store for mutation commands. Use the
ledger service with the ledger-scoped handle inside the same transaction:

1. Call `ledger.ClaimIdempotency(ctx, ledgerTx, scope, key, requestHash)`.
   - A fresh key returns `Claimed: true`. Run the command and finish with
     `ledger.CompleteIdempotency` before commit.
   - The same key and request hash returns `Replay` with the stored response.
     Return it without running the command.
   - A different request hash returns `ledger.ErrIdempotencyConflict`.
2. If the transaction rolls back, the claim disappears and the client can retry.
3. Completed rows are immutable. The ledger role may update only
   `response_status`, `response_body`, and `completed_at`, and only once.
4. One command posts at most one balanced ledger transaction. Use multiple
   entries for a compound posting.

`scope` names the command (for example `pool.deliver_quota`). `requestHash` must
be a canonical hash of the request. `body` must be valid JSON when present, and
money values in it must use scaled integers.

## Tests

Start the local database and run the checks:

```sh
make db-up
make check
make db-down
```

The PostgreSQL integration tests create and drop a temporary database. The test
login needs `CREATEDB` (local and CI setups use a superuser). They skip when
`TRANCHE_TEST_DATABASE_URL` is not set, so a plain `go test ./...` works without
PostgreSQL.

`make test` uses `TRANCHE_TEST_DATABASE_URL` when it is set. Otherwise it uses
`TEST_DATABASE_URL`, which defaults to
`postgres://postgres:postgres@localhost:5432/tranche_test?sslmode=disable`.

`make db-up` starts a `postgres:17-alpine` container on port 5432 and creates
the `tranche` and `tranche_test` databases. Override `POSTGRES_PORT`,
`POSTGRES_CONTAINER`, or `POSTGRES_IMAGE` to change it.

CI runs `make check` and `make migrate` once per pull request against a
`postgres:17-alpine` service. It does not run again when the pull request is
merged. The `main` guard runs once after merge.
