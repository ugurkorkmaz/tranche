# API contracts

`tranche` uses one protobuf source tree for gRPC, gRPC-Gateway, and OpenAPI
documentation. The files live under `proto/tranche/<domain>/v1/` with matching
packages such as `tranche.pool.v1`. Buf generates Go messages, gRPC server
code, and gRPC-Gateway code into `internal/contracts/`, and a merged
OpenAPI 2.0 document into `internal/api/`.

The `.proto` files are the primary API documentation. Every service, RPC,
message, field, enum, and enum value has a simple English comment that explains
its behavior, validation, and state rules. Read the proto files first; this
document covers the server, cross-cutting behavior, and tooling.

## Server process

`tranche serve` runs the gRPC server and gRPC-Gateway HTTP server in one process
alongside `tranche migrate`. Configuration comes from environment variables:

| Variable | Default | Meaning |
| --- | --- | --- |
| `TRANCHE_DATABASE_URL` | required | coordinator login connection URL |
| `TRANCHE_GRPC_ADDR` | `127.0.0.1:50051` | gRPC listen address; must be loopback when auth is `disabled` |
| `TRANCHE_HTTP_ADDR` | `127.0.0.1:8080` | Gateway HTTP listen address; must be loopback when auth is `disabled` |
| `TRANCHE_REQUEST_TIMEOUT` | `15s` | per-request timeout |
| `TRANCHE_DEMO_MODE` | `false` | enables demo-only endpoints such as clock advance and simulation studio |
| `TRANCHE_SIM_DATABASE_URL` | empty | isolated simulation database used by the demo-gated campaign simulation studio; must differ from the main database |
| `TRANCHE_CORS_ORIGINS` | empty | comma-separated browser origins allowed to call the Gateway; when unset no origin is allowed; `*` allows any origin for local experiments |
| `TRANCHE_AUTH_MODE` | `disabled` | `disabled` for local development or `jwt` |
| `TRANCHE_JWT_ISSUER` | required for `jwt` | expected `iss` claim |
| `TRANCHE_JWT_AUDIENCE` | required for `jwt` | expected `aud` claim (string or array) |
| `TRANCHE_JWT_HMAC_SECRET` | required for HS256 | shared secret, at least 16 bytes |
| `TRANCHE_JWT_PUBLIC_KEY_PEM` | required for RS256 | RSA public key PEM; set exactly one of secret/PEM |

When `TRANCHE_AUTH_MODE=disabled`, both listeners must bind loopback addresses
(`127.0.0.1:...`, `localhost:...`, or `[::1]:...`); wildcard or external
addresses fail configuration validation. With `TRANCHE_AUTH_MODE=jwt`, external
listen addresses are allowed and TLS may be terminated in front of the server.

Every non-health RPC runs inside a coordinator transaction created by the unary
interceptor; the transaction is available to handlers through
`api.TxFromContext`. The process shuts down gracefully on SIGINT/SIGTERM.
Health is exposed through the standard gRPC health service and `GET /healthz`
on the Gateway listener.

The Gateway listener also exposes public, unauthenticated utility routes:

- `GET /openapi.json` returns the merged OpenAPI 2.0 document embedded from
  `internal/api/tranche.swagger.json`.
- `GET /docs` serves a Swagger UI page that loads `/openapi.json`. The viewer
  assets come from a pinned CDN package; the spec itself is served locally.

## CORS

The Gateway wraps the HTTP mux in a CORS middleware. When a request carries an
allowed `Origin`, the response includes `Access-Control-Allow-Origin` with that
origin, `Vary: Origin`, and preflight `OPTIONS` requests return `204` with
`Access-Control-Allow-Methods: GET, POST, OPTIONS` and
`Access-Control-Allow-Headers: Authorization, Content-Type, X-Request-Id`.
Origins not in `TRANCHE_CORS_ORIGINS` receive no CORS headers, so browsers block
them. When `TRANCHE_CORS_ORIGINS` is unset no origin is allowed. Set
`TRANCHE_CORS_ORIGINS` to a comma-separated origin list to allow browser
clients. Each entry must be an `http` or `https` origin without a path, query,
or user info; `*` is accepted for local experiments.

## Idempotency and error mapping

Mutation RPCs must carry a non-empty `idempotency_key` matching their proto
contract. The interceptor rejects missing keys with `InvalidArgument` and a
`MISSING_IDEMPOTENCY_KEY` error detail before opening a transaction. Domain
commands claim and complete keys in the ledger idempotency store; reusing a key
with different content returns `AlreadyExists` and reason code
`IDEMPOTENCY_CONFLICT`.

Domain errors are mapped to gRPC statuses with `tranche.common.v1.Error`
details. The Gateway error handler renders the same fields as JSON (`code`,
`message`, `reason_code`, `field_violations`, `request_id`,
`idempotency_key`) with matching HTTP status codes. Validation errors include
`REQUEST_VALIDATION_FAILED`; policy rejections include `POLICY_REJECTED`;
unexpected internal errors hide details behind `internal error`.

## Authentication and RBAC

With `TRANCHE_AUTH_MODE=jwt`, every non-health RPC requires
`authorization: Bearer <token>` metadata. The Gateway forwards the HTTP
`Authorization` and `X-Request-Id` headers into gRPC metadata. Tokens are
verified locally with HS256 or RS256, `iss`, `aud`, `exp`, `nbf`, and non-empty
`sub`. Every member token must include a signed UUID `participant_id` claim;
missing or malformed member claims are rejected with `Unauthenticated` and code
`UNAUTHENTICATED`. Operator and admin tokens may omit `participant_id`, but a
supplied value must be a valid UUID. Operators and admins may access quotas and
collateral across participants; member ownership checks use only the signed
`participant_id` claim. Roles come from the `roles` array or singular `role`
claim; unknown roles are ignored.

Quota ownership is enforced per request against the persisted quota owner.
Members can read or mutate only quotas whose `participant_id` matches their
`participant_id` claim; list responses are scoped to their own quotas, and
cross-participant access returns `PermissionDenied` with code
`PERMISSION_DENIED`. Operators and admins may perform cross-participant
operations. With auth disabled, ownership checks are bypassed for local
development.

Roles are hierarchical: `member < operator < admin`. Every proto method has an
explicit minimum role:

- `member`: read pool/quota/liquidity position/collateral/clock/branches;
  request early exit; request quota transfer.
- `operator`: pool lifecycle and delivery operations, liquidity operations,
  collateral, lien, and default operations, ledger operations, policy
  evaluation, trace reads, policy reads, policy binding reads, virtual clock
  advance, branch writes, simulation runs, audit log reads, and outbox reads
  and replay.
- `admin`: policy signing keys, policy creation, policy versions, activation,
  and policy binding writes; admins satisfy every role.

Health, OpenAPI, and docs endpoints bypass auth. Unknown methods are denied. With
`TRANCHE_DEMO_MODE=false`, the demo method
`RuntimeService.AdvanceVirtualClock` returns `PermissionDenied` with code
`DEMO_MODE_DISABLED` even for admins; setting demo mode to `true` allows
operators and admins. The simulation run endpoints (`CreateSimRun`,
`StartSimRun`, `FinishSimRun`, `GetSimRun`, and `RunCampaignStudio`) use the
same demo-mode gate. Campaign reads require at least the member role; campaign
writes and studio runs require the operator role.
`TRANCHE_AUTH_MODE=disabled` explicitly bypasses token and role checks for local
development and only accepts loopback listener addresses. Clients on other hosts
cannot connect unless `TRANCHE_AUTH_MODE=jwt` is enabled.

## Implemented services

All six proto services (`LedgerService`, `PoolService`, `LiquidityService`,
`CollateralService`, `PolicyService`, `RuntimeService`) are registered on both
gRPC and the Gateway. Gateway routes call the gRPC server through an in-process
client connection, so auth, RBAC, demo gating, idempotency guard, transaction
handling, and error mapping apply equally to gRPC and REST requests.

- Ledger: post/replay/conflict transactions, get transaction, list accounts,
  and transaction reversal.
- Pool: create/get/activate/close/list pool, create/get/list quota, quota state
  transitions, schedule listing, lottery draw/run/get, allocation create/get/
  list, quota revision, quota installment payment recording with ledger
  posting and participation fee split to `org_fee_revenue`, participation fee
  summary reporting, early exit request/get, exit installment settlement, quota transfer
  create/get with the real collateral gate, and campaign catalog
  create/get/list/update/activate/archive.
- Policy: signing keys (register/list), policies, versions, signed activation,
  evaluation, evaluation trace listing (`GET /v1/policy-eval-traces`), and
  server-owned pool operation bindings (`POST /v1/policy-bindings`,
  `GET /v1/policy-bindings/{pool_id}/{operation}`, `GET /v1/policy-bindings`).
- Runtime: virtual clock (read/advance), branches (create/list), sim run
  lifecycle (create/start/finish/get), demo-only campaign simulation studio
  comparison (`POST /v1/simulation-studio/runs`), audit log listing
  (`GET /v1/audit-logs`), and outbox get/replay.
- Liquidity: liquidity position, reserve configuration, bridge facility
  create/list, tranche open/draw/repay, slip recording, and period-close
  waterfall with conservation report.
- Collateral: collateral create/get/list/release, valuations, lien create/
  list/release, default opening/get/list, and audited default actions.

### Policy bindings

Policy bindings are server-owned and keyed by `(pool_id, operation)` for
`ALLOCATION`, `REVISION`, and `TRANSFER`. Each binding pins one exact policy
version. `SetPolicyBinding` (`POST /v1/policy-bindings`) is admin-only and
accepts only an `ACTIVE` v2-schema policy version with a signed snapshot; it creates or
rebinds the existing row and writes an audit row in the same transaction.
Bindings are never deleted. `GetPolicyBinding`
(`GET /v1/policy-bindings/{pool_id}/{operation}`) and `ListPolicyBindings`
(`GET /v1/policy-bindings`) are operator reads.

Allocation, revision, and transfer commands never accept a caller-selected
policy, reason code, condition list, cash, liquidity, or clock as authority.
The server resolves the binding for the pool and operation after the
idempotency replay check and locked state read, before any mutation, and an
unbound pool operation fails closed (`NOT_FOUND`; invalid or unavailable bound
context returns `FAILED_PRECONDITION`; a rejected rule returns
`POLICY_REJECTED`). Bound evaluation requires a v2 context with server-derived
mutation and actor sections, honors a pinned `ACTIVE` or `SUPERSEDED` signed
version, and rejects `DRAFT`, `RETIRED`, and v1 bound versions. Create
allocation, revise quota, and transfer quota responses include
`evaluation_trace_id`; allocation plans include a server-derived
`POLICY_APPROVED` condition carrying that trace id. Successful revisions and
transfers also write a same-transaction `runtime.audit_logs` row
(`QUOTA_REVISED` / `QUOTA_TRANSFERRED`, entity id equal to the revision or
transfer id) whose metadata contains operation, pool id, quota id, pinned
policy version, and evaluation trace id, queryable through
`ListAuditLogs`; rolled-back commands leave no success audit row. The existing
`policy_version` request fields remain deprecated and ignored as authority.

Background worker operations (outbox claim/complete/fail, lease administration),
ledger reconciliation/snapshots, and payment adapters remain internal Go APIs
and are not exposed as public RPCs.

## Layout

| Proto package | Service | Main operations |
| --- | --- | --- |
| `tranche.common.v1` | none | shared money, error, reason code, pagination |
| `tranche.ledger.v1` | `LedgerService` | post and read ledger transactions, list accounts, reverse transactions |
| `tranche.pool.v1` | `PoolService` | pools, quotas, schedules, lottery draws, allocation plans, revisions, exits, transfers |
| `tranche.liquidity.v1` | `LiquidityService` | liquidity position, reserves, bridge facilities and tranches, slips, period close |
| `tranche.collateral.v1` | `CollateralService` | collateral, valuations, liens, defaults, default actions |
| `tranche.policy.v1` | `PolicyService` | signing keys, policies, versions, signed activation, evaluation, pool operation policy bindings |
| `tranche.runtime.v1` | `RuntimeService` | virtual clock, branches, simulation runs, outbox reads and replay |

Generated Go files are checked in under `internal/contracts/`, and the
generated OpenAPI document is checked in under `internal/api/`. Do not edit
them by hand; edit the `.proto` source and run `make proto-generate`.
`internal/api/embed.go` is a small hand-written wrapper that embeds the
generated spec into the server binary; it does not change when the spec is
regenerated.

## OpenAPI

`make proto-generate` runs `protoc-gen-openapiv2` after the Go and Gateway
plugins and writes one merged OpenAPI 2.0 (Swagger 2.0) document to
`internal/api/tranche.swagger.json`. The plugin uses `strategy: all` so all six
services merge into one file.

Generation settings live in `buf.gen.yaml` and `proto/openapi.yaml`:

- `json_names_for_fields=false` keeps protobuf field names in `snake_case`, so
  the spec matches the JSON field names that the Gateway sends and accepts.
- `openapi_configuration=proto/openapi.yaml` sets the API title, version,
  description, bearer authentication scheme, and shared error response. The
  error response points to the generated `v1Error` schema, which comes from
  `tranche.common.v1.Error`.
- `disable_default_errors=true` removes the generic gRPC status response so
  every operation documents only the real success schema and the shared
  `v1Error` response.

The spec includes all protobuf comments: the first paragraph of an RPC comment
becomes the operation summary, remaining paragraphs become its description,
and message and field comments become schema descriptions. The build checks
the spec in two ways:

- `make proto-check` fails when regenerating produces a diff in
  `internal/contracts` or `internal/api/tranche.swagger.json`.
- `internal/contracts/openapi_test.go` checks that every proto HTTP rule has a
  matching OpenAPI operation with summary, description, success schema, error
  schema, and `idempotency_key` in mutation bodies. It also checks that every
  schema and property is documented and uses `snake_case` names.

The document describes the REST surface only. gRPC callers use the same
messages and methods from the proto files. OpenAPI 3 is not generated in this
version: the stable grpc-gateway plugin emits Swagger 2.0, while the OpenAPI 3
plugin in grpc-gateway v2.35 is still marked alpha.

## Protobuf documentation rules

- Write comments in simple English: short sentences, active voice, common
  words. Explain what a field means, not just its name.
- Document every service, RPC, message, field, enum, and enum value. Include
  validation rules, required roles, idempotency behavior, state transitions,
  and money or date formats where they apply.
- Start each RPC comment with a one-sentence summary paragraph. Add a blank
  comment line (`//`) and then details. The OpenAPI generator uses the first
  paragraph as the operation summary.
- Keep CEL expressions, secrets, and environment-specific values out of proto
  comments. CEL text is policy data, not API documentation.
- Update the comments in the same pull request when behavior changes. Stale
  comments are API bugs because they become generated documentation.

## Tools and checks

```sh
make proto-tools    # install pinned Buf and protoc plugins into bin/
make proto-lint     # Buf STANDARD lint
make proto-generate # generate Go gRPC, Gateway, and OpenAPI files
make proto-check    # regenerate and fail if generated contract outputs differ
```

`buf.yaml` uses `STANDARD` lint rules and `FILE` breaking-change rules. The
`googleapis` dependency is pinned in `buf.lock`. The pinned tools are Buf,
`protoc-gen-go`, `protoc-gen-go-grpc`, `protoc-gen-grpc-gateway`, and
`protoc-gen-openapiv2`. CI installs the pinned tools, runs `make proto-lint` as
part of `make check`, and runs `make proto-check`.

## Conventions

- **Comments:** Every proto declaration carries a simple English comment.
  `internal/contracts/openapi_test.go` fails when a generated operation is
  missing its summary, description, or schema documentation.
- **Idempotency:** Every mutating RPC uses a non-GET HTTP method (currently
  `POST`) and has a direct `string idempotency_key` field marked required on its
  request message. `internal/contracts` reflects over all generated descriptors
  and fails if a mutation request is missing that field. Replay and conflict
  handling follow the ledger idempotency service.
- **Money:** Use `tranche.common.v1.Money` (`currency`, scaled integer `amount`,
  `scale`) or `CurrencySpec` when a record has no amount yet. Money never uses
  floating-point fields. Every Money input must carry explicit currency and
  scale matching the authoritative persisted pool, quota, or collateral unit;
  mismatches or missing units return `InvalidArgument` (`INVALID_ARGUMENT`) and
  are never reinterpreted in another currency.
- **Dates:** Calendar dates without time use ISO `YYYY-MM-DD` strings. Event and
  audit times use `google.protobuf.Timestamp`.
- **Policy expressions:** `expression` fields transport policy text that is
  stored in `policy.policy_versions`. CEL expressions are never embedded as
  literals or defaults in `.proto` files.
- **Policy evaluation:** `PolicyService.Eval` takes `EvalRequest` and returns
  `EvalResponse`. It is treated as a mutation because each decision writes an
  evaluation trace, so `EvalRequest` carries `idempotency_key`. The context has
  `pool`, `quota`, `liquidity`, and `clock` sections.
- **Signed activation:** `ActivatePolicyVersionRequest` carries a
  `SignedPolicySnapshot` with canonical payload, checksum, signature, key id,
  and signing time. Private keys never enter the API or database.
- **Payment adapters:** External bank, POS, and FAST adapters are internal Go
  interfaces only. They do not appear as provider RPCs in the v1 proto files.

## Errors and reason codes

`tranche.common.v1.Error` is the error detail shape carried in gRPC status
details and Gateway error responses:

- `code`: stable machine-readable error code
- `message`: safe message for the caller
- `reason_code`: `tranche.common.v1.ReasonCode` enum
- `field_violations`: optional field-level validation failures
- `request_id` and `idempotency_key`: correlation fields when known

`ReasonCode` is the shared decision and event vocabulary. Database `reason_code`
columns store the same code without the `REASON_CODE_` prefix (for example,
`REASON_CODE_EARLY_EXIT` maps to `EARLY_EXIT`). gRPC status codes map to normal
Gateway HTTP statuses such as `400`, `401`, `403`, `404`, `409`, `429`, and
`500`; callers should branch on gRPC status code, `Error.code`, and
`Error.reason_code`, not on message text.
