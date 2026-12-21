# API contracts

`tranche` uses one protobuf source tree for gRPC, gRPC-Gateway, and OpenAPI
documentation. The files live under `proto/tranche/<domain>/v1/` with matching
packages such as `tranche.pool.v1`. Buf generates Go messages, gRPC server
code, and gRPC-Gateway code into `gen/go/`, and a merged OpenAPI 2.0 document
into `gen/openapi/`.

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
| `TRANCHE_GRPC_ADDR` | `:50051` | gRPC listen address |
| `TRANCHE_HTTP_ADDR` | `:8080` | Gateway HTTP listen address |
| `TRANCHE_REQUEST_TIMEOUT` | `15s` | per-request timeout |
| `TRANCHE_DEMO_MODE` | `false` | enables demo-only endpoints such as clock advance and simulation studio |
| `TRANCHE_SIM_DATABASE_URL` | empty | isolated simulation database used by the demo-gated campaign simulation studio; must differ from the main database |
| `TRANCHE_CORS_ORIGINS` | `http://localhost:3000,http://127.0.0.1:3000` | comma-separated browser origins allowed to call the Gateway; `*` allows any origin for local experiments |
| `TRANCHE_AUTH_MODE` | `disabled` | `disabled` for local development or `jwt` |
| `TRANCHE_JWT_ISSUER` | required for `jwt` | expected `iss` claim |
| `TRANCHE_JWT_AUDIENCE` | required for `jwt` | expected `aud` claim (string or array) |
| `TRANCHE_JWT_HMAC_SECRET` | required for HS256 | shared secret, at least 16 bytes |
| `TRANCHE_JWT_PUBLIC_KEY_PEM` | required for RS256 | RSA public key PEM; set exactly one of secret/PEM |
| `TRANCHE_GITHUB_CLIENT_ID` | empty | GitHub OAuth App client ID; enables GitHub login when set with the fields below |
| `TRANCHE_GITHUB_CLIENT_SECRET` | empty | GitHub OAuth App client secret |
| `TRANCHE_GITHUB_REDIRECT_URL` | empty | public callback URL registered on the GitHub OAuth App, e.g. `http://localhost:8080/v1/auth/github/callback` |
| `TRANCHE_GITHUB_FRONTEND_URL` | empty | web client origin that receives the `#access_token=...` redirect |
| `TRANCHE_GITHUB_OPERATOR_LOGINS` | empty | comma-separated GitHub logins mapped to the `operator` role |
| `TRANCHE_GITHUB_ADMIN_LOGINS` | empty | comma-separated GitHub logins mapped to the `admin` role |
| `TRANCHE_GITHUB_DEFAULT_ROLE` | `member` | role used for GitHub logins not listed in the operator/admin allowlists |

Every non-health RPC runs inside a coordinator transaction created by the unary
interceptor; the transaction is available to handlers through
`api.TxFromContext`. The process shuts down gracefully on SIGINT/SIGTERM.
Health is exposed through the standard gRPC health service and `GET /healthz`
on the Gateway listener.

The Gateway listener also exposes public, unauthenticated utility routes:

- `GET /openapi.json` returns the merged OpenAPI 2.0 document embedded from
  `gen/openapi/tranche.swagger.json`.
- `GET /docs` serves a Swagger UI page that loads `/openapi.json`. The viewer
  assets come from a pinned CDN package; the spec itself is served locally.
- `GET /v1/client-config` returns public bootstrap metadata for the web client:
  `{"api_version":"v1","auth_mode":"disabled|jwt","demo_mode":true|false,"github_oauth_enabled":true|false,"github_login_url":"/v1/auth/github/login"}`.
  It contains no secrets and does not call gRPC.
- `GET /v1/auth/github/login` and `GET /v1/auth/github/callback` implement
  GitHub OAuth login when GitHub OAuth is configured (see below).

## Web client and CORS

The Flutter web client lives in `frontend/` and targets the web platform only.
See [frontend/README.md](../frontend/README.md) for local run steps, views, and
known gaps.

The Gateway wraps the HTTP mux in a CORS middleware. When a request carries an
allowed `Origin`, the response includes `Access-Control-Allow-Origin` with that
origin, `Vary: Origin`, and preflight `OPTIONS` requests return `204` with
`Access-Control-Allow-Methods: GET, POST, OPTIONS` and
`Access-Control-Allow-Headers: Authorization, Content-Type, X-Request-Id`.
Origins not in `TRANCHE_CORS_ORIGINS` receive no CORS headers, so browsers block
them. The default allows the Flutter web dev server on
`http://localhost:3000` and `http://127.0.0.1:3000`. Set
`TRANCHE_CORS_ORIGINS` to a comma-separated origin list in other environments.
Each entry must be an `http` or `https` origin without a path, query, or user
info; `*` is accepted for local experiments.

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
  collateral, lien, and default operations, ledger operations, policy
  evaluation, trace reads, and policy reads, virtual clock advance, branch
  writes, simulation runs, audit log reads, and outbox reads and replay.
- `admin`: policy signing keys, policy creation, policy versions, and
  activation; admins satisfy every role.

Health, OpenAPI, docs, and client-config endpoints bypass auth. Unknown methods
are denied. With
`TRANCHE_DEMO_MODE=false`, the demo method
`RuntimeService.AdvanceVirtualClock` returns `PermissionDenied` with code
`DEMO_MODE_DISABLED` even for admins; setting demo mode to `true` allows
operators and admins. The simulation run endpoints (`CreateSimRun`,
`StartSimRun`, `FinishSimRun`, `GetSimRun`, and `RunCampaignStudio`) use the
same demo-mode gate. Campaign reads require at least the member role; campaign
writes and studio runs require the operator role.
`TRANCHE_AUTH_MODE=disabled` explicitly bypasses token and role checks for local
development.

### GitHub OAuth login

GitHub OAuth is the interim browser login for the demo. It is enabled only when
`TRANCHE_AUTH_MODE=jwt` with an HMAC JWT secret and all four
`TRANCHE_GITHUB_*` connection variables (`CLIENT_ID`, `CLIENT_SECRET`,
`REDIRECT_URL`, `FRONTEND_URL`) are set; `ConfigFromEnv` rejects partial
configuration, so the server never starts with a half-configured login.

1. `GET /v1/auth/github/login` generates a random CSRF state, stores it in an
   `HttpOnly`, `SameSite=Lax` `tranche_oauth_state` cookie scoped to
   `/v1/auth/github`, and redirects to GitHub's authorize URL with
   `scope=read:user`.
2. `GET /v1/auth/github/callback` verifies the state against the cookie, clears
   the cookie, exchanges the authorization code at
   `https://github.com/login/oauth/access_token`, and reads
   `https://api.github.com/user`.
3. The GitHub login is mapped to a Tranche role: admin allowlist, then operator
   allowlist, then `TRANCHE_GITHUB_DEFAULT_ROLE`.
4. The server issues a short-lived HS256 JWT with the existing
   `TRANCHE_JWT_ISSUER`, `TRANCHE_JWT_AUDIENCE`, and HMAC secret, and redirects
   to `TRANCHE_GITHUB_FRONTEND_URL#access_token=<jwt>` (or
   `#auth_error=<message>` on failure). The fragment is not sent to servers or
   proxies.
5. API calls then use the same bearer verification described above. The
   frontend stores the token in browser `localStorage`, strips it from the
   address bar, and restores the session on reload.

GitHub OAuth App configuration for local development:

- Homepage URL: `http://localhost:3000`
- Authorization callback URL: `http://localhost:8080/v1/auth/github/callback`
- Environment:
  `TRANCHE_AUTH_MODE=jwt`, `TRANCHE_JWT_ISSUER`, `TRANCHE_JWT_AUDIENCE`,
  `TRANCHE_JWT_HMAC_SECRET` (at least 16 bytes), `TRANCHE_GITHUB_CLIENT_ID`,
  `TRANCHE_GITHUB_CLIENT_SECRET`, `TRANCHE_GITHUB_REDIRECT_URL`,
  `TRANCHE_GITHUB_FRONTEND_URL`, and optional
  `TRANCHE_GITHUB_OPERATOR_LOGINS`, `TRANCHE_GITHUB_ADMIN_LOGINS`,
  `TRANCHE_GITHUB_DEFAULT_ROLE`.

In `TRANCHE_AUTH_MODE=disabled` local demo mode the login screen still offers a
role picker and no token is needed.

### Localization

The web client ships Turkish (`tr`) and English (`en`). It picks the initial
language from `localStorage` or the browser locale (Turkish browsers start in
Turkish, others in English), and the language menu in the header and login
screen switches immediately. Enum and reason-code labels share the selected
language through `setFormattingLanguage`.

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
  evaluation, and evaluation trace listing (`GET /v1/policy-eval-traces`).
- Runtime: virtual clock (read/advance), branches (create/list), sim run
  lifecycle (create/start/finish/get), demo-only campaign simulation studio
  comparison (`POST /v1/simulation-studio/runs`), audit log listing
  (`GET /v1/audit-logs`), and outbox get/replay.
- Liquidity: liquidity position, reserve configuration, bridge facility
  create/list, tranche open/draw/repay, slip recording, and period-close
  waterfall with conservation report.
- Collateral: collateral create/get/list/release, valuations, lien create/
  list/release, default opening/get/list, and audited default actions.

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
| `tranche.policy.v1` | `PolicyService` | signing keys, policies, versions, signed activation, evaluation |
| `tranche.runtime.v1` | `RuntimeService` | virtual clock, branches, simulation runs, outbox reads and replay |

Generated files are checked in under `gen/`. Do not edit them by hand; edit
the `.proto` source and run `make proto-generate`. `gen/openapi/embed.go` is a
small hand-written wrapper that embeds the generated spec into the server
binary; it does not change when the spec is regenerated.

## OpenAPI

`make proto-generate` runs `protoc-gen-openapiv2` after the Go and Gateway
plugins and writes one merged OpenAPI 2.0 (Swagger 2.0) document to
`gen/openapi/tranche.swagger.json`. The plugin uses `strategy: all` so all six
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

- `make proto-check` fails when regenerating produces a diff in `gen/go` or
  `gen/openapi`.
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
make proto-check    # regenerate and fail if gen/go or gen/openapi has a diff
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
