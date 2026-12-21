# Pool and quota foundation

`internal/pool` owns the `pool` schema. This first M2 slice covers pool headers,
quota records, installment schedules, and state transition helpers. Delivery
strategies, revisions, exits, and transfers come in later slices.

## Pool lifecycle

`CreatePool` creates a `DRAFT` pool with:

- unique `code` and non-empty `name`
- explicit `currency` and `scale`
- delivery strategy: `LOTTERY`, `SEQUENTIAL`, `ACCELERATED`, `SPLIT`, or `REVISED`
- `policy_version`
- optional `branch_id`, `starts_on`, and `ends_on` (`YYYY-MM-DD`)

Allowed pool status transitions:

```text
DRAFT -> ACTIVE -> CLOSED
```

`ActivatePool` and `ClosePool` enforce these transitions and record idempotency
in the ledger store. `GetPool` reads one pool by id.

## Quota lifecycle and schedules

`CreateQuota` is allowed only for an `ACTIVE` pool. A quota starts in `PENDING`
with `paid_amount = 0`. It inherits currency and scale from the pool and inherits
missing delivery strategy, branch, and policy version values from the pool.

Validation rules:

- `quota_no` is unique inside the pool.
- `participant_id` is an opaque UUID.
- `target_amount`, `installment_amount`, `installment_count`, and `target_period`
  are positive.
- `installment_amount * installment_count == target_amount` with `int64`
  overflow detection.
- `starts_on` is required on the pool to generate schedule dates.

Schedules are generated for periods `1..installment_count` with amount
`installment_amount`, status `PLANNED`, and due dates starting at the pool
`starts_on` date. Month-end dates are clamped to the last day of each month
(for example, January 31 becomes February 28 in a non-leap year).

`GetQuota` reads a quota and `ListSchedules` returns its schedule ordered by
period number.

Quota transition helper:

```go
pool.CanTransitionQuotaState(from, to)
```

It covers the RFC-0001 state machine from `PENDING` through `DELIVERED` and the
side states (`RESCHEDULED`, `EARLY_EXIT_SETTLED`, `TRANSFERRED`,
`COLLATERAL_DEFAULT`). Later slices call these helpers when changing state.

## Idempotency

All mutations use the coordinator transaction and the ledger idempotency store:

- `pool.create_pool`
- `pool.activate_pool`
- `pool.close_pool`
- `pool.create_quota`

Repeating a key with the same request returns the stored result with
`Replayed: true` and adds no rows. Reusing a key with a different request returns
`ledger.ErrIdempotencyConflict`. Validation errors happen before claiming a key;
database errors roll back the claim.

## Scope boundary

This slice does not write ledger cash entries, outbox events, delivery
strategies, revisions, exits, or transfers. Funding decisions and cash postings
are handled by later M2 slices.
