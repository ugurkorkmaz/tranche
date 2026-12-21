# Runtime primitives

`internal/runtime` owns the `runtime` schema. M3-4 covers the virtual clock,
branches, audit log writes, and a PostgreSQL-backed state machine. Outbox
events, lease workers, retries, and replay follow in the next slice of #10.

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

## PostgreSQL state machine

`TransitionState` persists a generic expected-state transition:

- validates `machine_key`, entity UUID, non-empty `to_state`, and JSON metadata
- rejects `from_state == to_state`
- locks the current row in `runtime.entity_states` and requires its state to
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

## Scope boundary

This slice does not implement outbox events, lease claiming, worker retries,
outbox replay, `sim_runs`, or API handlers. Those flows land in the next slice
of #10.
