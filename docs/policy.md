# Policy engine

The policy module owns the `policy` schema and embeds `cel.dev/cel-go/cel`
directly in `internal/policy`. CEL expression text is stored in
`policy.policy_versions` rows, never embedded in proto files or engine code.

## Sandbox

The CEL environment exposes only four typed context variables from the generated
policy contract:

- `pool`: `EvalPoolContext`
- `quota`: `EvalQuotaContext`
- `liquidity`: `EvalLiquidityContext`
- `clock`: `EvalClockContext`
- `mutation`: `EvalMutationContext` (v2 bound writes; proposed operation intent)
- `actor`: `EvalActorContext` (v2 bound writes; server-derived subject and roles)

The v1 schema preserves the original pool/quota/liquidity/clock evaluation
behavior for manual `PolicyService.Eval`. Bound allocation, revision, and
transfer writes require a v2 policy version and v2 context; v1 policy versions
are rejected at binding time and v1 or missing mutation/actor sections fail
closed at evaluation. Bound contexts are built from locked persisted pool/quota
rows, persisted reserve/bridge liquidity, the persisted runtime clock time,
`clock.period` from the locked `ledger.pool_ledgers.open_period` in the same
transaction, server-derived actor identity, and the proposed request intent. Caller-supplied policy, cash, liquidity, and clock fields are
not authoritative. If a bound expression references `pool.available_pool_cash`,
evaluation fails closed with `ErrPolicyContextUnavailable` until an
authoritative per-pool ledger cash source exists.

No extension libraries, I/O functions, or randomness functions are registered.
Expressions are compiled, type-checked, and required to return `bool` before a
policy version can be stored. Invalid CEL is rejected before it reaches any
plan or allocation.

`policy.Limits` controls the sandbox budget per rule:

- `MaxExpressionBytes`: expression length, default 4096 bytes
- `MaxASTNodes`: parser/checker node limit including macro expansion, default 256
- `MaxInputBytes`: deterministic protobuf context size, default 64 KiB
- `MaxEvalTime`: wall-clock timeout for one evaluation, default 100 ms
- `MaxCostUnits`: CEL runtime cost limit, default 100000

Input bytes bound activation memory; AST node count bounds the compiled program;
CEL cost units bound runtime work and related allocations.

## Compiled rule cache

`Engine.CompileRule` keys the cache by policy key, version number, and checksum.
Recompiling the same immutable version returns the cached program. A new policy
version gets a new cache entry, and old cached versions remain usable.

`Engine.Evaluate` returns an `EvalOutcome` with the boolean result, reason code
(`POLICY_APPROVED` for true or `POLICY_REJECTED` for false), deterministic input
digest, JSON input summary, duration, cost units, and policy version label
`<policy_key>@<version>`.

## Versions and signed activation

`CreatePolicy` inserts a draft policy header. `CreatePolicyVersion`:

1. validates the expression with the CEL engine
2. computes `SHA-256(expression)` as the checksum
3. allocates the next version number when input `Version` is 0
4. stores a `DRAFT` row in `policy.policy_versions`
5. warms the compiled rule cache

Changing a policy creates a new version. Old versions stay in the table and can
still be evaluated after a newer version becomes active.

`ActivatePolicyVersion` requires an Ed25519 signature over the canonical snapshot
payload:

```json
{
  "policy_key": "delivery.savings_ratio",
  "version": 1,
  "expression": "quota.paid_amount.amount * 2 >= quota.target_amount.amount",
  "input_schema_version": "v1",
  "checksum": "<hex sha256 of expression>"
}
```

The engine checks that the signing key exists and is `ACTIVE`, checks the
payload matches the stored version, checks `SHA-256(payload)`, and verifies the
signature with the public key in `policy.signing_keys`. On success it inserts
an immutable `policy.policy_snapshots` row, marks the previous active version
`SUPERSEDED`, and activates the new version. Private keys never enter the
database, repo, or API.

`policy.CanonicalSnapshotPayload` builds the canonical payload for signing.
`ListSigningKeys` returns registered public signing keys ordered by id.

## Evaluation traces

`EvaluatePolicy` is an idempotent command backed by the ledger idempotency
store:

1. claims the command key under the `policy.evaluate` scope
2. loads the signed version and snapshot; draft versions and missing snapshots
   are rejected
3. compiles or reuses the cached CEL rule
4. evaluates against the context; limits and invalid results fail the command
   and roll back the claim
5. inserts an immutable `policy.eval_traces` row with:
   - `policy_key` and integer `policy_version`
   - `reason_code`: `POLICY_APPROVED` or `POLICY_REJECTED`
   - `input_digest`: SHA-256 of deterministic protobuf context bytes
   - `input_summary`: JSON with opaque ids, currency/scale, state, and integer amounts
   - `result`: `{"result": true|false}`
   - `duration_us`
   - `snapshot_id`
6. completes the idempotency record with the evaluation result

Repeated calls with the same key and input return the stored result and trace id
without adding a new trace row. A different context with the same key returns an
idempotency conflict.

`ListEvalTraces` returns immutable trace rows ordered by `created_at DESC, id
DESC` with parsed input summary and result JSON. Optional filters narrow by
`policy_key`, positive `policy_version`, and decision reason code
(`POLICY_APPROVED` or `POLICY_REJECTED`). Invalid versions and unsupported
reason codes return `ErrInvalidInput`. The public API exposes it as
`PolicyService.ListEvalTraces` (`GET /v1/policy-eval-traces`) for operators.

For multi-module commands, `EvaluatePolicyInCommand` loads the signed version,
evaluates it, and writes the trace without touching the ledger idempotency
store; the caller owns the surrounding idempotency claim and transaction.
`PlanAccelerated`, `ReviseQuota`, and `TransferQuota` use it so a failed
command or rejected policy rolls back the trace and claim together. A transfer
rejected by the collateral gate also rolls back its policy trace.

The test suite includes fixed-input/fixed-output fixtures for delivery savings
ratio, liquidity waterfall, early exit, transfer eligibility, revision cap,
default escalation, and clock window rules, plus invalid CEL, cache, limits,
signature, versioning, trace, and replay tests.

## Policy bindings

Pool operation policy is server-owned. `policy.policy_bindings` is keyed by
`(pool_id, operation)` for `ALLOCATION`, `REVISION`, and `TRANSFER`, and pins
one exact `policy_version_id`. Bindings have no cross-schema foreign key to the
pool schema; the binding command validates pool existence in the coordinator
transaction. Admin `SetPolicyBinding` accepts only an `ACTIVE` v2 policy version
with a signed snapshot, upserts the binding row, stores `bound_by`, and appends
an immutable runtime audit row in the same transaction. Bindings are updated in
place on rebind and are never deleted. Operator `GetPolicyBinding` and
`ListPolicyBindings` read them.

Mutation commands do not accept a caller-selected policy, reason code,
condition list, cash, liquidity, or clock as authority. They resolve the binding
for their pool and operation after the idempotency replay check and locked state
read, before any mutation, and fail closed when the binding is missing. Missing
or unsupported bindings return 4xx errors (`NOT_FOUND` for missing bindings,
`FAILED_PRECONDITION` for invalid/unavailable context). `EvaluateBoundPolicyInCommand`
evaluates the pinned v2 version through the normal signed-snapshot and trace
path; it honors `ACTIVE` and `SUPERSEDED` versions and rejects `DRAFT` and
`RETIRED` versions. Allocation, revision, and transfer results expose the
evaluation trace id; allocation plans also carry the server-derived
`POLICY_APPROVED` condition with that trace id. Successful revisions and
transfers append a same-transaction immutable `runtime.audit_logs` row
(`QUOTA_REVISED` / `QUOTA_TRANSFERRED`) whose `entity_id` is the resulting
revision/transfer id and whose metadata carries operation, entity id, pool id,
quota id, pinned policy version, and `evaluation_trace_id`; the actor is the
authenticated subject. Failed or rolled-back commands write no audit row.
Existing free-text `policy_version` columns and request fields remain for wire
compatibility but are overwritten by server labels and are not binding
authority.

`VerifySnapshots` re-verifies every stored signed snapshot against its policy
version content, checksum, signing-key material, and Ed25519 signature.
Retired keys are accepted for historical snapshots. The CLI command
`tranche verify-snapshots` prints a JSON report and fails with
`ErrSnapshotVerificationFailed` on any mismatch; see
[docs/recovery.md](./recovery.md).
