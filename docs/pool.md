# Pool and quota foundation

`internal/pool` owns the `pool` schema. M2-1 covers pool headers, quota records,
installment schedules, and state transition helpers. M2-2 adds allocation
plans, seeded lottery draws, sequential/split planning, and accelerated policy
delivery. M2-3 adds immutable quota revisions and early-exit plans. M2-4 adds
quota transfers with a collateral gate port. The liquidity waterfall comes in
the next slice (#7).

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

## List reads

The public API exposes read-only list methods with optional filters. They are
available to members and operators and do not require idempotency keys. The
current handlers return all matching rows; `page` fields are reserved for
future pagination and are left unset.

- `ListPools` returns pools ordered by `created_at DESC, id` and accepts an
  optional status filter (`DRAFT`, `ACTIVE`, or `CLOSED`).
- `ListQuotas` returns quotas ordered by `created_at DESC, id` and accepts
  optional `pool_id`, `participant_id`, and `state` filters. Non-empty ids must
  be UUIDs and the state must be a known quota state.
- `ListAllocations` returns allocation plans ordered by `period DESC,
  created_at, id` and accepts optional `pool_id` and `quota_id` filters.

Empty filters match every value. Unknown filters return validation errors
before any query runs.

## Quota payments

`RecordPayment` settles one full installment schedule row for a quota:

- The quota must be `ACTIVE`, `DELINQUENT`, `ELIGIBLE`, `SCHEDULED`,
  `DELIVERED`, or `RESCHEDULED`. `PENDING`, `EARLY_EXIT_SETTLED`,
  `TRANSFERRED`, and `COLLATERAL_DEFAULT` quotas reject payments.
- The schedule for `period_no` must exist and be `PLANNED` or `DUE`. `PAID`,
  `WAIVED`, and `CANCELLED` rows are rejected with `ErrInvalidTransition`.
  Missing schedules return `ErrScheduleNotFound`.
- The payment amount is the schedule amount. The schedule may also carry
  `fee_amount`, the participation fee share for that period. The quota
  `paid_amount` is increased by the installment and cannot exceed
  `target_amount`; `fee_paid_amount` is increased by the fee and cannot exceed
  `participation_fee_total`. Overflows or breaches return `ErrInvalidPayment`.
- The schedule is marked `PAID` with `paid_at`, and a `DELINQUENT` quota moves
  back to `ACTIVE`. Other allowed states stay unchanged.
- `paid_at` defaults to the current time. `policy_version` defaults to the
  quota policy version. `reference` is optional.

Inside the same coordinator transaction, the command inserts an immutable row
in `pool.payments` and posts an attributed balanced ledger transaction through
`ledger.PostPoolTransactionInCommand` using the same `pool.record_payment`
idempotency scope and key. The posting debits `pool_cash` for installment plus
fee, credits `participant_savings` (a liability account) for the installment,
and credits `org_fee_revenue` for a non-zero participation fee, with reason
code `QUOTA_PAYMENT`. The ledger attribution period is the pool's current open
period, while the payment row keeps the schedule `period_no`; the payment
`paid_at` value does not choose the cash period. If any step fails, the
schedule update, quota update, payment row, ledger entries, and idempotency
claim roll back together.

Idempotency uses scope `pool.record_payment`. Replaying the same key and
request returns the stored payment, quota, and schedule with `Replayed: true`;
reusing the key with different inputs returns `ledger.ErrIdempotencyConflict`.

The public API exposes this command as `PoolService.RecordQuotaPayment`
(`POST /v1/quotas/{quota_id}/payments`).

## Participation fees

Campaigns and quotas accept a fixed participation fee and/or a percentage of
the target amount in basis points (0 to 10000). `CalculateParticipationFee`
computes `fixed + round_half_up(target * bps / 10000)` using integer math and
rejects overflow. For quotas, `DistributeParticipationFee` spreads the total
across installment schedules, placing remainder minor units on earlier periods
so the schedule sum matches the quota total exactly. Campaigns expose the
computed total; quotas store fixed terms, total, and collected fee.

`PoolService.GetParticipationFeeSummary` (`GET /v1/participation-fees/summary`,
optional `pool_id`) aggregates expected, collected, and outstanding fees plus
collected installments and total collected cash per currency and scale. It
requires the operator role and is a read-only method.

## Allocation plans

`AllocationPlan` is the single plan shape for every delivery strategy:

- `quota_id`, `period`, `currency`, `scale`, `amount`
- `funding_mix` (`cash`, `reserve`, `bridge`, `slipped`, `hold`) with
  non-negative integer parts that sum to `amount`
- `conditions`: ordered `code` / `satisfied` / `detail` entries
- `policy_version` and `reason_code`

M2-2 strategies build hold-funded plans (`hold = amount`) with state `DRAFT`.
The period-close waterfall in #7 replaces the funding mix and state through
`liquidity.ClosePeriod`: funded allocations record `cash`, `reserve`, and
`bridge` parts, slipped allocations record `slipped = amount`, and held
allocations record `hold = amount`. `conditions` is stored as a JSON array in
`pool.allocations`.

Allocation states follow the RFC-0001 state machine exposed through
`CanTransitionAllocationState`: `DRAFT -> FUNDABILITY_CHECKED -> FUNDED_* |
SLIPPED_RESCHEDULED | ON_HOLD -> SETTLEMENT_PENDING -> SETTLED` (and
`COMPENSATED`). Waterfall helpers in `internal/pool` let the liquidity module
list period and on-hold allocations, apply funding decisions, and reschedule a
quota target period to `RESCHEDULED` without cross-schema SQL.

`CreateAllocation` requires the pool's `ALLOCATION` policy binding for every
delivery strategy. After the idempotency replay check it locks the pool row,
then the pool ledger state, then the quota row (the same pool-first order as
`ClosePeriod`), rejects a non-active pool or a period below the ledger
`open_period`, and evaluates the bound v2 policy before any mutation; a missing binding fails
closed with `policy.ErrBindingNotFound`, and a rejected rule returns
`ErrPolicyRejected` and rolls back the claim and trace. The server derives the
stored policy version label, strategy reason code, `POLICY_APPROVED` condition
with trace id, and response `evaluation_trace_id`; caller-provided
`policy_version`, `reason_code`, and `conditions` are ignored as authority.
Client currency/scale/amount validation still applies. Quotas must be `ACTIVE`
or `ELIGIBLE`; plan currency/scale must match the quota; plan amount cannot
exceed the quota target. Accelerated and revised delivery also run the
collateral delivery gate before inserting the allocation. If `draw_entry_id` is
set, the draw entry must be selected and belong to the same quota, pool, and
period. `GetAllocation` reads the persisted plan and conditions.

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

`PlanAccelerated(ctx, tx, engine, gate, input)` uses the same pool
`ALLOCATION` binding as ordinary allocation through
`policy.EvaluateBoundPolicyInCommand` inside the same command transaction. The
v2 context is built from locked persisted pool/quota state, persisted reserve and
bridge liquidity, the persisted runtime clock, server-derived actor, and the
proposed allocation intent; caller-supplied policy, cash, liquidity, and clock
fields are deprecated and ignored. If a bound policy references
`pool.available_pool_cash`, evaluation fails closed with
`policy.ErrPolicyContextUnavailable` because there is no authoritative
per-pool ledger cash source yet.

- Policy approval runs `gate.VerifyDeliveryCollateral` for the quota target
  amount before creating the allocation. A gate failure returns
  `ErrCollateralNotVerified` and rolls back the policy trace, idempotency
  claim, and allocation.
- Approved delivery creates a hold-funded allocation with reason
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

## Quota revisions

`ReviseQuota` changes future quota terms while preserving history:

- `EffectivePeriod` is the first period affected by the revision.
- `NewTargetAmount`, `NewInstallmentAmount`, and `NewTermMonths` must be
  positive, and `NewTermMonths >= EffectivePeriod`.
- `NewTargetAmount` must equal the sum of already-paid/active schedule amounts
  before `EffectivePeriod` plus `NewInstallmentAmount` for every period from
  `EffectivePeriod` through `NewTermMonths`; inconsistent revisions are rejected.
- Revisions do not redistribute participation fees. The resulting active
  schedule fee rows must still sum to `participation_fee_total`; a revision that
  would leave fees short or over is rejected.
- Existing schedules before `EffectivePeriod` are never changed.
- Any schedule at or after `EffectivePeriod` in `DUE`, `PAID`, or `WAIVED`
  state rejects the revision.
- Future `PLANNED` schedules are updated in place with the new installment
  amount. New periods up to `NewTermMonths` are inserted with due dates derived
  from pool `starts_on`; existing periods past `NewTermMonths` are marked
  `CANCELLED` (rows are not deleted).
- An immutable `pool.revisions` row stores old and new target amount,
  installment amount, term months, `policy_version`, and `reason_code`.
- `installment_count` is treated as term months; `target_period` remains the
  delivery period.

Every revision evaluates the pool `REVISION` binding through
`policy.EvaluateBoundPolicyInCommand` in the same transaction after locking the
pool row, pool ledger state, and quota row, rejecting a non-active pool or an
`effective_period` below the ledger `open_period`, and before inserting the
revision. The v2 mutation context carries
the proposed effective period, target amount, installment amount, and term
months; missing bindings fail closed. Rejection returns `ErrPolicyRejected` and
changes nothing, while approval stores the bound `<policy_key>@<version>` label,
sets `reason_code=REVISION` regardless of caller input, returns the trace
id in `evaluation_trace_id`, and appends a same-transaction
`runtime.audit_logs` row (`QUOTA_REVISED`) linking the revision id, pool id,
pinned policy version, actor, and trace id. Idempotency uses scope
`pool.revise_quota`.

## Early exit

`RequestExit(ctx, tx, gate, input)` creates an early-exit plan from paid-in
principal only:

- The collateral gate must approve the exit. The real gate rejects exits while
  an unresolved default, active lien, or unclosed collateral exists; a gate
  failure returns `ErrCollateralNotVerified` and rolls back the idempotency
  claim and any exit rows.
- `PrincipalBase` must equal the quota's `paid_amount`; future commitments are
  not included.
- The quota must be `ACTIVE` or `DELIVERED`. `DELINQUENT` quotas reject early
  exits because no delinquent settlement transition is defined; cure the
  delinquency first.
- `WithheldAmount + SettlementAmount == PrincipalBase` with non-negative
  amounts.
- `LUMP_SUM` exits are rejected until a real lump-sum settlement workflow
  exists; no dead-end exit claim is created.
- `INSTALLMENTS` exits need `FIXED_DATE`, `LIQUIDITY_TRIGGERED`, or `HYBRID`
  and `max_months > 0`. The settlement amount is split equally across
  installments; any remainder goes to the last installment. Fixed/hybrid due
  dates start at `FirstDueOn` (or today in UTC) and advance monthly with
  month-end clamping; liquidity-triggered rows keep `due_on` null.
- Only one open exit (`REQUESTED`, `APPROVED`, or `SETTLING`) is allowed per
  quota.
- Default reason code is `EARLY_EXIT`; idempotency scope is `pool.request_exit`.

`SettleExitInstallment` marks one installment `PAID` with `paid_at`, increments
exit `paid_amount`, moves the exit to `SETTLING`, and when the final installment
is paid moves the exit to `SETTLED` and the quota to `EARLY_EXIT_SETTLED`.
In the same transaction it posts an attributed ledger entry: debit
`participant_savings`, credit `pool_cash` for the installment; on the final
installment the withheld amount also moves into `reserve_buffer` (debit) with
`pool_retained_surplus` (credit) and increases persisted reserve availability,
which may exceed its target. Idempotency scope is
`pool.settle_exit_installment`. `GetExit` reads an exit with its installments.

## Quota transfer

`TransferQuota` moves a quota to a new participant in one command transaction:

```go
pool.TransferQuota(ctx, tx, engine, gate, input)
```

Validation rules:

- `quota_id` and `to_participant_id` are UUIDs; the destination must differ
  from the quota's current participant.
- `transfer_fee` must not be negative. `fee_payer` is one of `NONE`,
  `TRANSFEROR`, `TRANSFEREE`, or `SHARED`. A zero fee requires `NONE`; a
  non-zero fee requires one of the other payers.
- The quota must be in a state that may transfer: `ACTIVE` or `DELIVERED`
  (`CanTransitionQuotaState(state, TRANSFERRED)`).
- Only one open transfer (`REQUESTED`, `COLLATERAL_VERIFIED`, or `APPROVED`)
  is allowed per quota. A partial unique index enforces this in the database.
- Every transfer evaluates the pool `TRANSFER` binding through
  `policy.EvaluateBoundPolicyInCommand` in the same transaction after locking
  the pool row, pool ledger state, and quota row, rejecting a non-active pool,
  and before inserting the transfer. The v2 mutation context carries
  the proposed receiver, fee, and fee payer; missing bindings fail closed.
  Approval stores the `<policy_key>@<version>` label, returns the trace id
  in `evaluation_trace_id`, and appends a same-transaction `runtime.audit_logs`
  row (`QUOTA_TRANSFERRED`) linking the transfer id, pool id, pinned policy
  version, actor, and trace id; rejection returns `ErrPolicyRejected` and
  changes nothing. Caller-supplied policy, cash, liquidity, and clock fields
  are deprecated and ignored.

Lifecycle and persistence:

- The transfer row records `REQUESTED -> COLLATERAL_VERIFIED -> APPROVED ->
  COMPLETED` with `completed_at` set on completion. `CanTransitionTransferState`
  exposes the allowed transfer transitions.
- `CollateralGate` is a port with `VerifyTransferCollateral`,
  `VerifyDeliveryCollateral`, and `VerifyExitCollateral` methods, all called
  inside the caller's transaction. Returning an error fails the command with
  `ErrCollateralNotVerified` and rolls back the mutation, policy trace, and
  idempotency claim.
- `collateral.NewGate()` is the real gate implementation. For a `DELIVERED`
  quota transfer it requires pledged active lien coverage of at least the quota
  target amount and moves pledged collateral ownership to the receiver; active
  quota transfers do not require coverage. Unresolved defaults block transfers.
- `StubCollateralGate` accepts every operation for isolated pool tests that do
  not exercise collateral rules.
- On success, `quota_id` stays the same, `participant_id` moves to the receiver,
  and the quota keeps its operational state (`ACTIVE` or `DELIVERED`) so the
  same quota continues under the new participant. Terms, schedules, and
  allocations are not rewritten.
- The transfer row stores `TRANSFER` as its reason code. `TRANSFER_FEE` is
  reserved for fee ledger entries; fee cash postings are not part of this
  slice.
- Idempotency uses scope `pool.transfer_quota`. Replaying the same key returns
  the stored transfer and quota with `Replayed: true` without re-running the
  policy, collateral gate, or quota update. Changed inputs with the same key
  return `ledger.ErrIdempotencyConflict`.
- `GetTransfer` reads one transfer by id.

## Campaign catalog

`pool.campaigns` stores reusable product/campaign templates. A campaign has a
unique `code`, `name`, optional `description`, `product_type`, and a lifecycle:

```text
DRAFT -> ACTIVE -> ARCHIVED
DRAFT -> ARCHIVED
```

`CreateCampaign` creates a DRAFT row, `UpdateCampaign` replaces fields only
while DRAFT, `ActivateCampaign` moves DRAFT to ACTIVE, and `ArchiveCampaign`
moves DRAFT/ACTIVE to ARCHIVED. Reads are `GetCampaign` and `ListCampaigns`
(optional status filter). Each mutation has its own ledger idempotency scope
(`pool.create_campaign`, `pool.update_campaign`, `pool.activate_campaign`,
`pool.archive_campaign`).

Validation rules:

- `currency`/`scale` apply to every money field.
- `term_months` is between 1 and 360; `target_period` is between 1 and
  `term_months`.
- `installment_amount * term_months == target_amount` with overflow detection.
- `delivery_strategy` is one of `LOTTERY`, `SEQUENTIAL`, `ACCELERATED`,
  `SPLIT`, `REVISED`.
- `split_count` defaults to 2 and must be between 1 and 24 and not exceed
  target amount units.
- `reserve_target` and `bridge_cap` are non-negative; `bridge_fee_bps` is
  between 0 and 100000.
- `early_exit_allowed`, `transfer_allowed`, and `revision_allowed` control
  which simulator events a campaign permits.

The public API exposes campaign CRUD/listing through `PoolService`; the
simulation studio uses the full campaign as its deterministic input.

## Scope boundary

`internal/pool` writes attributed ledger cash entries for payments and
early-exit settlements. Funding decisions (reserve/bridge/slip/hold) live in
`internal/liquidity` (#7), the real collateral gate lives in
`internal/collateral` (#9), and outbox events remain out of scope for these
commands. Legacy pools without a ledger baseline fail closed until an admin
initializes one.
