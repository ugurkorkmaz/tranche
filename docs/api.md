# API contracts

`tranche` uses one protobuf source tree for gRPC and gRPC-Gateway. The files live
under `proto/tranche/<domain>/v1/` with matching packages such as
`tranche.pool.v1`. Buf generates Go messages, gRPC server code, and
gRPC-Gateway code into `gen/go/`.

## Server process

`tranche serve` runs the gRPC server and gRPC-Gateway HTTP server in one process
alongside `tranche migrate`. Configuration comes from environment variables:

| Variable | Default | Meaning |
| --- | --- | --- |
| `TRANCHE_DATABASE_URL` | required | coordinator login connection URL |
| `TRANCHE_GRPC_ADDR` | `:50051` | gRPC listen address |
| `TRANCHE_HTTP_ADDR` | `:8080` | Gateway HTTP listen address |
| `TRANCHE_REQUEST_TIMEOUT` | `15s` | per-request timeout |
| `TRANCHE_DEMO_MODE` | `false` | enables demo-only endpoints such as clock advance |
| `TRANCHE_AUTH_MODE` | `disabled` | `disabled` for local development or `jwt` |
| `TRANCHE_JWT_ISSUER` | required for `jwt` | expected `iss` claim |
| `TRANCHE_JWT_AUDIENCE` | required for `jwt` | expected `aud` claim (string or array) |
| `TRANCHE_JWT_HMAC_SECRET` | required for HS256 | shared secret, at least 16 bytes |
| `TRANCHE_JWT_PUBLIC_KEY_PEM` | required for RS256 | RSA public key PEM; set exactly one of secret/PEM |

Every non-health RPC runs inside a coordinator transaction created by the unary
interceptor; the transaction is available to handlers through
`api.TxFromContext`. The process shuts down gracefully on SIGINT/SIGTERM.
Health is exposed through the standard gRPC health service and `GET /healthz`
on the Gateway listener.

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
`sub`. Roles come from the `roles` array or singular `role` claim; unknown roles
are ignored. Invalid or missing tokens return `Unauthenticated` with code
`UNAUTHENTICATED`.

Roles are hierarchical: `member < operator < admin`. Every proto method has an
explicit minimum role:

- `member`: read pool/quota/liquidity position/collateral/clock/branches;
  request early exit; request quota transfer.
- `operator`: pool lifecycle and delivery operations, liquidity operations,
  collateral and default operations, ledger operations, policy evaluation and
  reads, runtime clock advance and branches.
- `admin`: policy signing keys, policy creation, policy versions, and
  activation; admins satisfy every role.

Health endpoints bypass auth. Unknown methods are denied. With
`TRANCHE_DEMO_MODE=false`, the demo method
`RuntimeService.AdvanceVirtualClock` returns `PermissionDenied` with code
`DEMO_MODE_DISABLED` even for admins; setting demo mode to `true` allows
operators and admins. `TRANCHE_AUTH_MODE=disabled` explicitly bypasses token and
role checks for local development.

## Implemented services

All six proto services (`LedgerService`, `PoolService`, `LiquidityService`,
`CollateralService`, `PolicyService`, `RuntimeService`) are registered on both
gRPC and the Gateway. Gateway routes call the gRPC server through an in-process
client connection, so auth, RBAC, demo gating, idempotency guard, transaction
handling, and error mapping apply equally to gRPC and REST requests.

- Ledger: post/replay/conflict transactions, get transaction, list accounts,
  and transaction reversal.
- Pool: create/get/activate/close pool, create/get quota, quota state
  transitions, schedule listing, lottery draw/run/get, allocation create/get,
  quota revision, early exit request/get, exit installment settlement, and
  quota transfer create/get with the real collateral gate.
- Policy: signing keys (register/list), policies, versions, signed activation,
  and evaluation.
- Runtime: virtual clock (read/advance), branches (create/list), sim run
  lifecycle (create/start/finish/get), and outbox get/replay.
- Liquidity: liquidity position, reserve configuration, bridge facilities,
  tranche open/draw/repay, slip recording, and period-close waterfall with
  conservation report.
- Collateral: collateral create/get/release, valuations, lien create/list/
  release, default opening/read, and audited default actions.

Background worker operations (outbox claim/complete/fail, lease administration),
ledger reconciliation/snapshots, and payment adapters remain internal Go APIs
and are not exposed as public RPCs.

## Layout

| Proto package | Service | Main operations |
| --- | --- | --- |
| `tranche.common.v1` | none | shared money, error, reason code, pagination |
| `tranche.ledger.v1` | `LedgerService` | post and read ledger transactions, list accounts |
| `tranche.pool.v1` | `PoolService` | pools, quotas, lottery draws, allocation plans, revisions, exits, transfers |
| `tranche.liquidity.v1` | `LiquidityService` | reserves, bridge facilities and tranches, slip events |
| `tranche.collateral.v1` | `CollateralService` | collateral, valuations, defaults, default actions |
| `tranche.policy.v1` | `PolicyService` | signing keys, policies, versions, activation, evaluation |
| `tranche.runtime.v1` | `RuntimeService` | virtual clock and branches |

Generated files are checked in. Do not edit them by hand; edit the `.proto`
source and run `make proto-generate`.

## Tools and checks

```sh
make proto-tools    # install pinned Buf and protoc plugins into bin/
make proto-lint     # Buf STANDARD lint
make proto-generate # generate Go gRPC and Gateway code
make proto-check    # regenerate and fail if gen/go has a diff
```

`buf.yaml` uses `STANDARD` lint rules and `FILE` breaking-change rules. The
`googleapis` dependency is pinned in `buf.lock`. CI installs the pinned tools,
runs `make proto-lint` as part of `make check`, and runs `make proto-check`.

## Conventions

- **Idempotency:** Every mutating RPC uses a non-GET HTTP method (currently
  `POST`) and has a direct `string idempotency_key` field marked required on its
  request message. `internal/contracts` reflects over all generated descriptors
  and fails if a mutation request is missing that field. Replay and conflict
  handling follow the ledger idempotency service.
- **Money:** Use `tranche.common.v1.Money` (`currency`, scaled integer `amount`,
  `scale`) or `CurrencySpec` when a record has no amount yet. Money never uses
  floating-point fields.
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
