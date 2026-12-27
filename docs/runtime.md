# Runtime primitives

`internal/runtime` owns the `runtime` schema. M3-4 covers the virtual clock,
branches, audit log writes, and a PostgreSQL-backed state machine. M3-5 adds
transactional outbox events, lease-based claims, the outbox worker, retry and
replay commands, plus basic `sim_runs` lifecycle commands.

## Virtual clock

`GetVirtualClock` reads the single persisted clock row (`now_at`, `tick`,
`updated_at`) seeded by migration `00007`.

`AdvanceVirtualClock` advances the clock by a positive whole-microsecond
duration and increments `tick` by one in the same transaction:

- durations below one microsecond, non-microsecond precision, zero, and
  negative durations return `ErrInvalidInput`
- idempotency uses scope `runtime.advance_virtual_clock`
- replay returns the stored clock with `Replayed: true`; changed inputs with
  the same key return `ledger.ErrIdempotencyConflict`

Period logic is deterministic because callers pass the virtual clock value as
the evaluation/period context instead of reading wall-clock time directly.

## Branches

`CreateBranch` creates an active branch reference with non-empty code and name.
Duplicate codes return `ErrBranchExists`. Idempotency uses scope
`runtime.create_branch`.

`ListBranches` returns branches ordered by code then id.

## Audit log

`WriteAuditLogInCommand` appends one immutable audit row inside a caller-owned
transaction:

- `actor_ref`, `action`, and `entity_type` are required
- `entity_id` is an optional UUID
- `policy_version` and `reason_code` are optional
- `metadata` defaults to `{}` and must be valid JSON

`runtime.audit_logs` is append-only: the module role has no `UPDATE` or
`DELETE` grant and a trigger rejects both for every role. If the caller's
transaction rolls back, the audit row rolls back with it.

`ListAuditLogs` returns immutable audit rows ordered by `created_at DESC, id
DESC`. Optional exact filters narrow by `actor_ref`, `action`, `entity_type`,
and `entity_id`; a non-empty `entity_id` must be a UUID. The public API exposes
it as `RuntimeService.ListAuditLogs` (`GET /v1/audit-logs`) for operators.

## PostgreSQL state machine

`TransitionState` persists a generic expected-state transition:

- validates `machine_key`, entity UUID, non-empty `to_state`, and JSON metadata
- rejects `from_state == to_state`
- takes a transaction-scoped advisory lock per `(machine_key, entity_id)` so
  concurrent first transitions (absent row) and transitions serialize, then
  locks the current row in `runtime.entity_states` and requires its state to
  equal `from_state` (or no row and empty `from_state` for the first step)
- upserts `runtime.entity_states` with the new state, policy version, and
  reason code
- appends an immutable row to `runtime.state_transitions` with `from_state`,
  `to_state`, policy version, reason code, and metadata
- idempotency uses scope `runtime.transition_state`; stale transitions return
  `ErrInvalidTransition` and roll back the claim

`GetEntityState` returns the current state or `ErrStateNotFound`.
`ListStateTransitions` returns history ordered by transition id.
`runtime.state_transitions` is append-only with an immutability trigger.

## Transactional outbox

`WriteOutboxEventInCommand` writes an outbox event inside the caller's
transaction, so the domain change and its outbox row commit or roll back
together. It requires `aggregate_type`, `aggregate_id` (UUID), `event_type`,
`dedupe_key`, and valid JSON `payload` (default `{}`). Reusing a dedupe key with
identical content returns the existing event with `Replayed: true`; changed
content returns `ErrOutboxDedupeConflict`.

`ClaimOutboxEvents` leases up to 100 pending events for one owner:

- selects `PENDING` rows whose `available_at` is due and whose claim is empty or
  expired, using `FOR UPDATE SKIP LOCKED`
- sets `claimed_by`, `claimed_until`, `last_attempt_at`, and increments
  `attempts`
- active claims by another worker are not returned until their lease expires

`CompleteOutboxEvent` marks an event `PUBLISHED` only when the caller still owns
the claim, sets `published_at`, and clears claim fields. Otherwise it returns
`ErrOutboxNotOwned`.

`FailOutboxEvent` records `last_error`, clears the claim, and either schedules a
retry by moving `available_at` forward as `PENDING` or marks the event `FAILED`
once `attempts >= max_attempts`.

`ReplayOutboxEvent` requeues one event as `PENDING` with a fresh retry budget
(`attempts` reset to 0), clears expired claims, published time, and last error,
and uses ledger idempotency scope `runtime.replay_outbox_event`. Replay is
rejected with `ErrOutboxClaimActive` while a non-expired worker claim is
active; only expired claims are cleared. `GetOutboxEvent` reads one event by
event id.

Delivery is at-least-once: a worker that crashes after claiming leaves a lease
that expires so another worker can reclaim the event; consumers should be
idempotent by `event_id` or `dedupe_key`. The outbox replay procedure and
rollback steps are in [docs/recovery.md](./recovery.md).

## Leases and worker

`AcquireLease` takes a lease when it is free, expired, or already owned by the
caller; another active owner gets `acquired: false`. `RenewLease` extends an
active lease held by the caller and `ReleaseLease` expires it; both return
`ErrLeaseNotHeld` for non-owners.

`Worker.RunOnce` claims one batch, invokes `Handler` for each event, and then
records either `CompleteOutboxEvent` or `FailOutboxEvent` in separate
transactions. Zero values default to batch size 10, lease TTL 30 seconds, and
max attempts 5; owner and handler are required.

## Simulation runs

`CreateSimRun` queues a `PENDING` run with name, seed, and scenario
(idempotency scope `runtime.create_sim_run`). `StartSimRun` moves `PENDING` to
`RUNNING`, stamps `started_at`, and records the caller clock or current virtual
clock as `clock_at`. `FinishSimRun` moves `RUNNING` to `COMPLETED` or `FAILED`,
stamps `finished_at`, stores the invariant report JSON, and preserves or
updates `clock_at`. `GetSimRun` reads one run. The public RPCs for simulation
run lifecycle require demo mode; outside demo mode they fail with
`PERMISSION_DENIED` and code `DEMO_MODE_DISABLED`.

The deterministic scenario engine lives in `internal/simulator` and runs through
`tranche simulate` or the demo-gated `RunCampaignStudio` API against the
isolated simulation database, never writing simulator rows to the main API
database. See [docs/simulator.md](./simulator.md) for scenarios, campaign
parameters, invariants, and the isolated database gate.

## Scope boundary

This slice does not implement automatic outbox emission from domain commands
or the simulation scenario engine.
