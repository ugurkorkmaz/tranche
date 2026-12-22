<div align="center">

# tranche

**Open-source, self-hosted savings finance & pool core**

Participants save in installments. The pool delivers in turn — by lottery, order, early delivery, or split delivery. Every movement is policy-checked, idempotent, and recorded in an immutable double-entry ledger.

[![CI](https://github.com/ugurkorkmaz/tranche/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/ugurkorkmaz/tranche/actions/workflows/ci.yml)
[![Go 1.27.5](https://img.shields.io/badge/Go-1.27.5-00ADD8?logo=go&logoColor=white)](https://go.dev)
[![PostgreSQL 17](https://img.shields.io/badge/PostgreSQL-17-4169E1?logo=postgresql&logoColor=white)](https://www.postgresql.org)
[![Flutter Web](https://img.shields.io/badge/Flutter-Web-02569B?logo=flutter&logoColor=white)](https://flutter.dev)
[![OpenAPI 2.0](https://img.shields.io/badge/OpenAPI-2.0-6BA539?logo=openapiinitiative&logoColor=white)](docs/api.md)
[![License: Apache 2.0](https://img.shields.io/badge/License-Apache%202.0-blue.svg)](./LICENSE)
[![RFC-0001 v1.0.0](https://img.shields.io/badge/RFC-0001-v1.0.0-2ea44f.svg)](./RFC.md)

</div>

> [!IMPORTANT]
> The design is fixed in [RFC-0001](./RFC.md) (v1.0.0). Read it before you write code or contracts.

## Why tranche?

Most savings-pool software hides its rules inside application code. `tranche` keeps them explicit:

- **One Go binary, six isolated modules** — `ledger`, `policy`, `pool`, `liquidity`, `collateral`, and `runtime`. Each module owns its PostgreSQL schema and talks to the others through Go interfaces, never cross-schema SQL.
- **Exact money, always** — scaled integers only, no floats. Every posting is double-entry, and every period close passes a zero-tolerance conservation check.
- **Policy, not hard-coded magic** — sandboxed CEL rules with versions, signed snapshots, runtime limits, and full evaluation traces.
- **Safe to retry** — every mutation is idempotent by key, corrections are reversals instead of edits, and side effects flow through a transactional outbox with lease-based workers.
- **Ready to explore** — gRPC and REST from one protobuf tree, generated OpenAPI 2.0 with Swagger UI, and a bilingual Flutter web console with a one-click demo story.

## How it fits together

```mermaid
flowchart TB
    Web["Flutter Web Console<br/>Member · Operator · Admin · TR / EN"] --> API

    subgraph Process["tranche — single Go binary"]
        API["gRPC Services + gRPC-Gateway REST<br/>JWT auth · RBAC · idempotency · demo gate"]
        subgraph Modules["Domain modules"]
            Pool["pool"] --> Policy["policy"]
            Pool --> Ledger["ledger"]
            Liquidity["liquidity"] --> Pool
            Liquidity --> Ledger
            Collateral["collateral"] --> Pool
            Collateral --> Ledger
            Runtime["runtime"] --> Pool
            Runtime --> Ledger
        end
        API --> Modules
    end

    Modules --> DB[("PostgreSQL 17<br/>one schema per module<br/>ledger · pool · liquidity<br/>collateral · policy · runtime")]
```

## What's inside

| Area | Highlights |
| --- | --- |
| **Ledger** | Immutable double-entry postings, idempotency keys, reversals, reconciliation, checksummed snapshots |
| **Pools & quotas** | Pool lifecycle, installment schedules, seeded lottery draws, sequential/split/accelerated delivery planning, immutable quota revisions, early exits, quota transfers, participation-fee campaigns |
| **Liquidity** | Reserve buffer, bridge facilities and tranches, slip events, period-close waterfall with repayment priority and conservation checks |
| **Collateral & default** | Collateral records, valuations, liens, release flow, audited default escalation, and a real collateral gate wired into delivery, transfer, and exit checks |
| **Policy engine** | Sandboxed, versioned CEL policies, signed activations, evaluation traces, runtime limits |
| **Runtime** | Virtual clock, branches, audit logs, PostgreSQL state machine, transactional outbox, lease-based retries/replay, simulation-run lifecycle |
| **API** | Six proto services — ledger, pool, liquidity, collateral, policy, runtime — with gRPC/Gateway handlers, OpenAPI 2.0 at `GET /openapi.json`, Swagger UI at `GET /docs`, JWT auth, RBAC, and demo-mode gating |
| **Web client** | Web-only Flutter client under `frontend/` with Turkish and English copy, a layperson overview, one-click guided demo, live list-backed selectors, installment payment capture, GitHub OAuth login, and role-gated Member, Operator, and Admin panels |
| **Operations** | Deterministic simulator on an isolated database, `verify-ledger`, `verify-snapshots`, and a local PostgreSQL PITR restore drill |

## Try it in minutes

**Prerequisites:** Go 1.27.5+, Docker (for local PostgreSQL 17), and Make. Flutter 3.50.1+ is needed only for the web console.

```sh
# 1. Prepare the repository and database
git clone https://github.com/ugurkorkmaz/tranche.git
cd tranche
make setup          # install local Git hooks
make proto-tools    # optional: pinned Buf + protoc plugins for regenerating contracts
make db-up          # start local PostgreSQL 17
make migrate        # apply forward-only migrations

# 2. Start the API server (gRPC :50051, HTTP :8080)
TRANCHE_DATABASE_URL='postgres://postgres:postgres@localhost:5432/tranche?sslmode=disable' \
TRANCHE_DEMO_MODE=true \
go run ./cmd/tranche serve
```

In a second terminal, start the Flutter web console:

```sh
make web-deps
make web-run        # Flutter web on http://localhost:3000
```

Then:

- Open **http://localhost:3000**, switch to the **Operator** preview role, and press **Demo havuzunu oluştur / Create demo pool** to watch a full story: four participants, a seeded lottery draw, reserve funding, a bridge-backed delivery, and a zero-tolerance period close.
- Open **http://localhost:8080/docs** for Swagger UI, or **http://localhost:8080/openapi.json** for the raw OpenAPI 2.0 contract.

## Documentation

| Document | What you'll find |
| --- | --- |
| [RFC-0001](./RFC.md) | The locked design: invariants, module boundaries, schemas, state machines, policy and security rules |
| [Database](./docs/database.md) | Schemas, capability roles, grants, and the `SET LOCAL search_path` rule |
| [API contracts](./docs/api.md) | Protobuf documentation rules, OpenAPI generation, Gateway rules, CORS, auth, RBAC, and errors |
| [Ledger](./docs/ledger.md) | Ledger core API, exact money, idempotency, reversal, reconciliation, snapshots |
| [Policy](./docs/policy.md) | CEL sandbox, limits, signed activation, and evaluation traces |
| [Pool](./docs/pool.md) | Pool and quota foundation, schedules, draws, delivery plans, revisions, exits, transfers |
| [Liquidity](./docs/liquidity.md) | Reserves, bridge facilities, tranches, slips, and the period-close waterfall |
| [Collateral](./docs/collateral.md) | Collateral, valuations, liens, and default escalation |
| [Runtime](./docs/runtime.md) | Virtual clock, branches, audit log, state machine, outbox, and workers |
| [Simulator](./docs/simulator.md) | Deterministic scenarios, invariants, and the isolation gate |
| [Recovery](./docs/recovery.md) | Backup/PITR, restore drill, outbox replay, and signed policy snapshot runbooks |
| [Web client](./frontend/README.md) | Flutter web setup, roles, views, and known gaps |

## Development cheatsheet

| Command | Purpose |
| --- | --- |
| `make setup` | Set local Git hooks |
| `make proto-tools` | Install pinned Buf and protoc plugins |
| `make db-up` | Start local PostgreSQL 17 |
| `make check` | RFC check, proto lint, format check, vet, build, and tests |
| `make migrate` | Apply database migrations |
| `go run ./cmd/tranche serve` | Start gRPC + Gateway server (docs at `/docs`) |
| `make simulate` | Run deterministic simulator (requires demo mode + sim DB URL) |
| `make verify-ledger` | Reconcile all ledger transactions with zero tolerance |
| `make verify-snapshots` | Verify stored signed policy snapshots |
| `make restore-drill` | Run local PostgreSQL PITR restore and ledger/snapshot checks |
| `make proto-generate` | Generate Go gRPC, Gateway, and OpenAPI files from protos |
| `make proto-check` | Fail if generated proto outputs are stale |
| `make web-deps` | Install Flutter web client dependencies |
| `make web-run` | Run the Flutter web client in Chrome on port 3000 |
| `make web-check` | Format check, analyze, test, and build the web client |
| `make db-down` | Stop local PostgreSQL |

Run `make help` for all targets.

## Status

`tranche` is under active development. The database foundation, API contracts, ledger core, sandboxed policy engine, and pool delivery planning are in place:

- Isolated module schemas, capability roles, forward-only migrations, idempotent postings, reversals, reconciliation, and snapshots.
- Versioned CEL policies, signed snapshots, evaluation traces, and runtime limits.
- Pool lifecycle, quotas, installment schedules, allocation plans, seeded lottery draws, sequential/split planning, accelerated delivery, immutable quota revisions, early-exit plans, and quota transfers.
- Liquidity primitives and the period-close waterfall with repayment priority and conservation checks.
- Collateral, valuation, lien, and default escalation primitives, with the real collateral gate wired into pool delivery, transfer, and exit checks.
- Runtime virtual clock, branches, audit logs, PostgreSQL state machine, transactional outbox, lease-based worker retries/replay, and sim run lifecycle.
- gRPC/REST server foundation with health, idempotency guard, transaction interceptor, error mapping, JWT auth, RBAC roles, demo-mode gating, and gRPC/Gateway handlers for all six proto services.
- Public API flows for pool, waterfall, collateral, sim run, outbox replay, ledger reversal, idempotent quota installment payment recording with balanced ledger postings, filtered list endpoints, and operator audit log and policy evaluation trace listings.
- Full simple-English protobuf documentation and generated OpenAPI 2.0 at `GET /openapi.json` with Swagger UI at `GET /docs`.
- Web-only Flutter client with Turkish/English copy, layperson overview, guided demo, live selectors, installment payment capture, GitHub OAuth login with persistent browser sessions, role-gated Member/Operator/Admin panels, quota revision/transfer/allocation/bridge/collateral/default forms, audit and policy trace lists, campaign and participation-fee pricing, user roles, and system status.
- The deterministic simulation runner lives in `internal/simulator` and runs through `tranche simulate` or the demo-gated campaign simulation studio against an isolated database. It is internal tooling and not exposed in the product UI.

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
