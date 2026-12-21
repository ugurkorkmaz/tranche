# Database

`tranche` uses one PostgreSQL 17 database with one schema per module. No schema
name ends with `_schema`. Modules talk through Go interfaces, not through
cross-schema SQL or joins.

## Schemas and roles

| Schema | Capability role | Core tables |
| --- | --- | --- |
| `ledger` | `tranche_ledger` | `accounts`, `transactions`, `entries`, `idempotency_keys`, `snapshots` |
| `pool` | `tranche_pool` | `pools`, `quotas`, `schedules`, `allocations`, `revisions`, `exits`, `transfers` |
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

`PUBLIC` has no privileges on the module schemas, tables, functions, or the
`public` schema. The `public` schema only holds Goose migration history and is
not available to module roles.

Append-only tables have `SELECT` and `INSERT` grants only. These tables also
have triggers that reject `UPDATE` and `DELETE`:

- `ledger.transactions`, `ledger.entries`, and `ledger.snapshots`
- `pool.revisions`
- `liquidity.slip_events`
- `collateral.valuations`
- `policy.eval_traces`
- `runtime.audit_logs`

`ledger.accounts` is seeded with the chart of accounts from RFC-0001 Section 6.
The ledger also has a deferred constraint trigger that rejects a transaction
unless its debits equal its credits.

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

Do not connect the app as the migration user. For each module, create one login
role and grant it only the matching capability role:

```sql
CREATE ROLE tranche_pool_login LOGIN PASSWORD 'replace-me';
GRANT tranche_pool TO tranche_pool_login;
```

Use one login role per module. Do not grant several module roles to the same
login role.

All module SQL must run inside `database.WithModuleTx`:

```go
err := database.WithModuleTx(ctx, pool, database.Pool, func(tx pgx.Tx) error {
	return tx.QueryRow(ctx, `SELECT count(*) FROM pools`).Scan(&count)
})
```

`WithModuleTx` starts a transaction, runs `SET LOCAL ROLE`, and sets a
transaction-local `search_path` to the module schema. Commit or rollback resets
both settings, so a pooled connection never leaks module context. Never set
`search_path` at the session level.

Cross-schema identifiers are stored as plain UUIDs with no foreign key. Read
another module's data through its Go interface, not with SQL.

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
