# tranche

`tranche` is an open source, self-hosted savings finance and pool core. It runs as one Go binary with a module for each domain. Each module has its own PostgreSQL schema.

The design is fixed in [RFC-0001](./RFC.md) (v1.0.0). Read it before you write code or contracts.

## Status

Database foundation, API contracts, the ledger core, the sandboxed policy
engine, and pool delivery planning are in place: isolated module schemas,
capability roles, forward-only migrations, idempotent postings, reversals,
reconciliation, snapshots, versioned CEL policies, signed snapshots, evaluation
traces, runtime limits, pool lifecycle, quotas, installment schedules,
allocation plans, seeded lottery draws, sequential/split planning, accelerated
policy delivery, immutable quota revisions, early-exit plans, quota transfers
with a collateral gate port, liquidity primitives, the period-close waterfall
with repayment priority and conservation checks, collateral, valuation, and
lien primitives, collateral default escalation with audited actions, and the
real collateral gate wired into pool delivery, transfer, and exit checks, plus
runtime virtual clock, branches, audit logs, the PostgreSQL state machine,
transactional outbox, lease-based worker retries/replay, basic sim run
lifecycle, the gRPC/REST server foundation with health, idempotency guard,
transaction interceptor, error mapping, JWT auth, RBAC roles, and demo-mode
gating, and gRPC/Gateway handlers for all six proto services: ledger, pool,
liquidity, collateral, policy, and runtime, with the public API expanded for
end-to-end pool, waterfall, collateral, sim run, outbox replay, and ledger
reversal flows, idempotent quota installment payment recording with balanced
ledger postings, filtered list endpoints for pools, quotas, allocations,
bridge facilities, collateral, and defaults, and operator audit log and policy
evaluation trace listings. The protobuf contracts carry full simple English documentation
for every service, RPC, message, field, and enum, and the server serves a
generated OpenAPI 2.0 spec at `GET /openapi.json` with a Swagger UI page at
`GET /docs`. A web-only Flutter client lives under `frontend/` with Turkish
and English product copy, a layperson overview, a one-click guided demo story,
live list-backed selectors, installment payment capture, GitHub OAuth login
with persistent browser sessions, and role-gated Member and Operator views
with quota revision, transfer, allocation, bridge facility, and
collateral/default forms, plus read-only audit log and policy evaluation trace
lists. Separate member, operator, and admin panels cover plans and manual
payments, daily operations, company summary, campaign and participation fee
pricing, user roles, audit records, and system status in Turkish and English.
The deterministic
simulation runner lives in `internal/simulator` and runs through
`tranche simulate` or the demo-gated campaign simulation studio against an
isolated database; it is internal tooling and not exposed in the product UI.

## Development

Common commands:

```sh
make setup          # set local Git hooks
make proto-tools    # install pinned Buf and protoc plugins
make db-up          # start local PostgreSQL 17
make check          # RFC check, proto lint, format check, vet, build, and tests
make migrate        # apply database migrations
go run ./cmd/tranche serve # start gRPC + Gateway server (docs at /docs)
make simulate       # run deterministic simulator (requires demo mode + sim DB URL)
make verify-ledger  # reconcile all ledger transactions with zero tolerance
make verify-snapshots # verify stored signed policy snapshots
make restore-drill  # run local PostgreSQL PITR restore and ledger/snapshot checks
make proto-generate # generate Go gRPC, Gateway, and OpenAPI files from protos
make proto-check    # fail if generated proto outputs are stale
make web-deps       # install Flutter web client dependencies
make web-run        # run the Flutter web client in Chrome on port 3000
make web-check      # format check, analyze, test, and build the web client
make db-down        # stop local PostgreSQL
```

Run `make help` for all targets. See [docs/database.md](./docs/database.md) for
roles, grants, and the `SET LOCAL search_path` rule,
[docs/api.md](./docs/api.md) for the protobuf documentation rules, OpenAPI
generation, Gateway contract rules, and CORS,
[frontend/README.md](./frontend/README.md) for the Flutter web client setup,
roles, and known gaps,
[docs/ledger.md](./docs/ledger.md) for the ledger core API,
[docs/policy.md](./docs/policy.md) for the policy engine, limits, signed
activation, and evaluation traces, [docs/pool.md](./docs/pool.md) for the pool
and quota foundation, [docs/liquidity.md](./docs/liquidity.md) for the
liquidity primitives and waterfall, [docs/collateral.md](./docs/collateral.md)
for collateral primitives, [docs/runtime.md](./docs/runtime.md) for runtime
primitives, [docs/simulator.md](./docs/simulator.md) for the deterministic
simulator scenarios, invariants, and isolation gate, and
[docs/recovery.md](./docs/recovery.md) for backup/PITR, restore drill, outbox
replay, and signed policy snapshot runbooks.

## How we work

- Every change starts with an issue and goes through a pull request.
- Do not push to `main`.
- Keep pull requests small and linked to one issue.
- CI must pass before merge.
- See [CONTRIBUTING.md](./CONTRIBUTING.md) for the full flow.

## Project board

Work is tracked on the [tranche project board](https://github.com/users/ugurkorkmaz/projects/10).

## License

Licensed under the [Apache License 2.0](./LICENSE).
