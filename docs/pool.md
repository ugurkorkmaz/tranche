# Pool and quota foundation

`internal/pool` owns the `pool` schema. M2-1 covers pool headers, quota records,
installment schedules, and state transition helpers. M2-2 adds allocation
plans, seeded lottery draws, sequential/split planning, and accelerated policy
delivery. Revisions, exits, and transfers come in later slices.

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

## Allocation plans

`AllocationPlan` is the single plan shape for every delivery strategy:

- `quota_id`, `period`, `currency`, `scale`, `amount`
- `funding_mix` (`reserve`, `bridge`, `slipped`, `hold`) with non-negative
  integer parts that sum to `amount`
- `conditions`: ordered `code` / `satisfied` / `detail` entries
- `policy_version` and `reason_code`

M2-2 strategies build hold-funded plans (`hold = amount`) with state `DRAFT`.
The liquidity waterfall in M2-3 later replaces the funding mix and state.
`conditions` is stored as a JSON array in `pool.allocations`.

`CreateAllocation` validates the plan, persists it with idempotency scope
`pool.create_allocation`, and returns it with `Replayed: true` on a repeated
request. Quotas must be `ACTIVE` or `ELIGIBLE`; plan currency/scale must match
the quota; plan amount cannot exceed the quota target. If `draw_entry_id` is set,
the draw entry must be selected and belong to the same quota, pool, and period.
`GetAllocation` reads the persisted plan and conditions.

## Delivery strategies

### Seeded lottery

`RunDraw` runs one draw for a lottery pool with:

- `pool_id`, `period`, `draw_no`, non-empty `seed`
- algorithm `sha256-fisher-yates-v1`
- `policy_version` (pool policy version when omitted)

Candidates are quotas in the pool with state `ACTIVE` or `ELIGIBLE`, ordered by
`quota_no` then id. The seed generates a SHA-256 counter stream used for an
unbiased Fisher-Yates shuffle; one winner is selected per draw. The `draws` row
and ordered `draw_entries` snapshot are append-only and store
`policy_version=...` and `reason_code=LOTTERY_DRAW`.

`ReplayDraw` recomputes the winner from the seed and ordered entries and
verifies the stored selection. `GetDraw` loads a draw with its entries. The
same seed and candidate list always select the same winner.

`BuildLotteryPlan` builds a hold-funded plan for a selected quota; pass the
selected `draw_entry_id` to `CreateAllocation` so the allocation links to the
draw.

### Sequential and split plans

`BuildSequentialPlans(quotas, period)` sorts quotas deterministically by
`quota_no` then id and returns one hold-funded plan per quota with condition
`SEQUENTIAL_ORDER` and reason `SEQUENTIAL_DELIVERY`.

`BuildSplitPlans(quota, startPeriod, sliceCount)` splits the quota target across
consecutive periods. Base slices are equal; any remainder goes to the final
slice. Each plan has condition `SPLIT_SLICE` and reason `SPLIT_DELIVERY`. A
count larger than the scaled target amount is rejected.

Both builders keep `policy_version` from the quota and require positive periods.

### Accelerated policy delivery

`PlanAccelerated` evaluates a signed policy version through
`policy.EvaluatePolicyInCommand` inside the same command transaction. The
policy context is built from the pool and quota plus caller-provided liquidity
and clock contexts and available pool cash.

- Policy approval creates a hold-funded allocation with reason
  `ACCELERATED_DELIVERY`, `policy_version` label `<policy_key>@<version>`, and
  condition `POLICY_APPROVED` whose detail is the evaluation trace id.
- Policy rejection writes the evaluation trace, returns `approved: false` with
  reason `POLICY_REJECTED`, and creates no allocation.
- Idempotency scope `pool.plan_accelerated` returns the same trace id and
  allocation on replay; changed inputs conflict.

## Quota state transitions

`TransitionQuotaState` applies RFC-0001 transitions through the state helper and
idempotency scope `pool.transition_quota`. For example,
`PENDING -> ACTIVE -> ELIGIBLE -> SCHEDULED -> DELIVERED`.

## Scope boundary

M2-2 does not write ledger cash entries or outbox events, and does not make
reserve/bridge/slip/hold funding decisions. Revisions, exits, transfers, and
the liquidity waterfall are handled by later slices.
