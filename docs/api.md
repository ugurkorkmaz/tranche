# API contracts

`tranche` uses one protobuf source tree for gRPC and gRPC-Gateway. The files live
under `proto/tranche/<domain>/v1/` with matching packages such as
`tranche.pool.v1`. Buf generates Go messages, gRPC server code, and
gRPC-Gateway code into each service module at `internal/<service>/v1/`; shared
types go to `internal/common/v1/`.

## Layout

| Proto package | Service | Generated Go package | Main operations |
| --- | --- | --- | --- |
| `tranche.common.v1` | none | `internal/common/v1` | shared money, error, reason code, pagination |
| `tranche.ledger.v1` | `LedgerService` | `internal/ledger/v1` | post and read ledger transactions, list accounts |
| `tranche.pool.v1` | `PoolService` | `internal/pool/v1` | pools, quotas, lottery draws, allocation plans, revisions, exits, transfers |
| `tranche.liquidity.v1` | `LiquidityService` | `internal/liquidity/v1` | reserves, bridge facilities and tranches, slip events |
| `tranche.collateral.v1` | `CollateralService` | `internal/collateral/v1` | collateral, valuations, defaults, default actions |
| `tranche.policy.v1` | `PolicyService` | `internal/policy/v1` | signing keys, policies, versions, activation, evaluation |
| `tranche.runtime.v1` | `RuntimeService` | `internal/runtime/v1` | virtual clock and branches |

Generated files are checked in next to the service module. Do not edit them by
hand; edit the `.proto` source and run `make proto-generate`. Because the
generated Go packages live under `internal/`, only this Go module can import
them; external clients use gRPC or the Gateway REST/JSON API from the public
proto sources under `proto/`.

## Tools and checks

```sh
make proto-tools    # install pinned Buf and protoc plugins into bin/
make proto-lint     # Buf STANDARD lint
make proto-generate # generate Go gRPC and Gateway code into module directories
make proto-check    # regenerate and fail if generated code has a diff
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
