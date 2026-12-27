# Liquidity

`internal/liquidity` owns the `liquidity` schema. M2-5 covers the liquidity
primitives used by the period-close waterfall: pool reserves, bridge facilities,
bridge tranches, and slip events. M2-6 adds the period-close waterfall,
repayment priority, and zero-tolerance conservation checks.

## Reserves

`ConfigureReserve` creates or updates the reserve target for a pool:

- `pool_id` is a UUID.
- `currency`, `scale`, and non-negative `target_amount` follow the ledger money
  rules.
- `policy_version` is required.
- Reconfiguring an existing reserve keeps its `available_amount`, updates
  `target_amount` and `policy_version`, and rejects currency or scale changes.
- Idempotency uses scope `liquidity.configure_reserve`. Replaying the same
  request returns the stored reserve with `Replayed: true`; changed inputs with
  the same key return `ledger.ErrIdempotencyConflict`.

`GetReserve` loads one pool reserve or returns `ErrReserveNotFound`.
`GetLiquidityPosition` returns the optional reserve plus all bridge tranches for
a pool ordered by creation time and id.

## Bridge facilities

`CreateBridgeFacility` registers a facility with:

- unique `code` and non-empty `provider_name`
- positive `cap_amount` with explicit currency and scale
- `fee_bps` between 0 and 100000
- required `policy_version`
- status `ACTIVE`

Duplicate codes return `ErrBridgeFacilityExists`. Idempotency uses scope
`liquidity.create_bridge_facility`. `GetBridgeFacility` reads one facility by id.

## Bridge tranches

`OpenBridgeTranche` opens capacity under an active facility for a pool:

- facility and pool are UUIDs; the facility must be `ACTIVE`
- currency and scale must match the facility
- `principal_amount` is positive
- `due_on` is optional (`YYYY-MM-DD`)
- `policy_version` defaults to the facility policy version
- committed principal is the sum of tranche principal in `AVAILABLE`, `DRAWN`,
  `PARTIALLY_REPAID`, and `OVERDUE_ESCALATED` states; opening a tranche that
  would exceed the facility cap returns `ErrBridgeCapExceeded`
- the tranche starts in `AVAILABLE` with zero outstanding amount, null
  `opened_at`/`repaid_at`, and reason code `FUNDED_BY_HYBRID_BRIDGE`

`DrawBridgeTranche` moves an `AVAILABLE` tranche to `DRAWN`, sets
`outstanding_amount = principal_amount`, stamps `opened_at`, and computes
`fee_amount = floor(principal_amount * fee_bps / 10000)` with `fee_paid = 0`.
Drawing requires the facility to be `ACTIVE`.

`RepayBridgeTranche` applies a positive repayment in the tranche currency:

- the tranche must be `DRAWN`, `PARTIALLY_REPAID`, or `OVERDUE_ESCALATED`
  (or `AVAILABLE` is rejected with `ErrBridgeTrancheNotDrawn`)
- repaying more than `outstanding_amount` returns `ErrBridgeOverpayment`
- partial repayment moves to `PARTIALLY_REPAID`; repaying the remainder moves
  to `REPAID` with `repaid_at` set
- `policy_version` defaults to the stored tranche value and the reason code is
  `BRIDGE_REPAYMENT`

Allowed tranche transitions are exposed by `CanTransitionBridgeTrancheState`:

```text
AVAILABLE -> DRAWN | CAPPED_REJECTED
DRAWN -> PARTIALLY_REPAID | REPAID | OVERDUE_ESCALATED
PARTIALLY_REPAID -> PARTIALLY_REPAID | REPAID | OVERDUE_ESCALATED
OVERDUE_ESCALATED -> PARTIALLY_REPAID | REPAID
```

Database constraints enforce the lifecycle fields: `AVAILABLE` has zero
outstanding and no timestamps, `DRAWN` has full principal outstanding and
`opened_at`, `PARTIALLY_REPAID` has a positive outstanding below principal, and
`REPAID` has zero outstanding with `repaid_at` set.

Mutation idempotency scopes:

- `liquidity.open_bridge_tranche`
- `liquidity.draw_bridge_tranche`
- `liquidity.repay_bridge_tranche`

`GetBridgeTranche` reads one tranche by id.

## Slip events

`RecordSlip` appends one immutable slip event with allocation, pool, and quota
ids, `from_period > 0`, `to_period > from_period`, non-negative
`slipped_amount`, required `policy_version`, and reason code
`SLIPPED_RESCHEDULED` by default. Idempotency uses scope
`liquidity.record_slip`.

`liquidity.slip_events` is append-only: the module role has no `UPDATE` or
`DELETE` grant, and a trigger rejects `UPDATE` and `DELETE` for every role.

## Period-close waterfall

`ClosePeriod` closes one pool period in a single idempotent command
(scope `liquidity.close_period`). Inputs include `pool_id`, `period`,
currency/scale, `policy_version`, `slip_delta_periods`, `max_slip_count`,
optional `facility_id`, `max_bridge_fee_bps`, and optional `bridge_due_on`.
The legacy `opening_cash`, `cash_in`, and `exits_paid` request fields remain for
wire compatibility but are deprecated and must be zero; the close derives
opening cash, gross quota-payment cash in (including fees), early-exit cash
paid, bridge activity, and reserve balances from attributed ledger entries.
The pool must already be initialized and `period` must equal the current open
period, so periods close sequentially. A legacy pool initialized with an
explicit opening period starts directly at that period without replaying
earlier closes.

Order of operations:

1. **Bridge repayment priority:** ledger-derived period cash first pays unpaid
   bridge fees and outstanding principal for the pool's tranches ordered by
   overdue first, then opened time, creation time, and id. This happens before funding new deliveries. Principal repayment uses
   the same lifecycle rules as `RepayBridgeTranche`.
2. **Deferred commitments:** earlier-period `ON_HOLD` allocations are funded
   from remaining cash in period/creation order when the full amount is
   available. They move to `FUNDED_BY_RESERVE` with `cash = amount`.
3. **Current-period `DRAFT` allocations:** allocations are processed in
   creation order. Each allocation is funded from available cash, then reserve
   available balance, then a bridge tranche opened and drawn for the exact
   remaining shortfall. The auto-selected bridge facility is the lowest-fee
   active facility in the matching currency/scale with enough remaining cap and
   `fee_bps <= max_bridge_fee_bps`; an explicit `facility_id` must exist and be
   active.
   - Fully internally funded allocations get `FUNDED_BY_RESERVE` with reason
     `FUNDED_BY_RESERVE`.
   - Allocations using bridge liquidity get `FUNDED_BY_HYBRID_BRIDGE` with reason
     `FUNDED_BY_HYBRID_BRIDGE`; the funding mix records `cash`, `reserve`, and
     `bridge` parts that sum to the allocation amount.
   - If no layer can fully fund an allocation, it is slipped to
     `period + slip_delta_periods` while the slip counter is below
     `max_slip_count` (`0` means no slip limit): a `SLIPPED_RESCHEDULED` slip
     event is appended, the allocation records `slipped = amount`, and the
     quota `target_period` moves to the new period (state becomes `RESCHEDULED`
     when allowed).
   - Once the slip limit is reached, unfunded allocations stay `ON_HOLD` with
     `hold = amount`, reason `ON_HOLD`, the close `policy_version`, and no cash
     movement or ledger inconsistency.
4. **Reserve refill:** leftover cash tops up the reserve available balance up
   to the configured reserve target unless it is already at or above target
   (early-exit withheld amounts may raise it above target). Remaining cash
   stays as closing cash.

Every slip, hold, and funding update keeps `policy_version` and a non-empty
`reason_code`. A pool period can be closed at most once: replaying with the same
caller key, or with a different key and the same business payload, returns the
stored result with `Replayed: true` and applies no cash again. Changed inputs
conflict with `ledger.ErrIdempotencyConflict`, whether the caller key is reused
or a different key targets an already-closed `(pool_id, period)`. A successful
close advances `ledger.pool_ledgers.open_period`; drift between attributed
ledger balances and persisted pool/reserve/bridge state fails and rolls back
the whole close.

## Ledger cash posting map

All cash-impacting commands post balanced ledger transactions in the same
coordinator transaction with server-assigned pool/period attribution:

- Quota payment: debit `pool_cash` for installment plus fee, credit
  `participant_savings` and `org_fee_revenue`.
- Early-exit installment: debit `participant_savings` for settlement, credit
  `pool_cash`; on the final installment the withheld amount moves to reserve
  with debit `reserve_buffer` and debit `participant_savings`, credit
  `pool_cash` and `pool_retained_surplus`. Reserve availability increases by
  the withheld amount and may exceed its target.
- Bridge draw: debit `pool_cash`, credit `bridge_payable`. Allocation payout
  debits `participant_savings` and credits `pool_cash` once; bridge cash is
  never credited to `bridge_payable` a second time.
- Bridge repayment and fee: debit `bridge_payable` and `bridge_fee_expense`,
  credit `pool_cash`.
- Allocation payout: debit `participant_savings`, credit `pool_cash`.
- Reserve use/refill moves between `pool_cash` and `reserve_buffer`.

Lump-sum exit requests are rejected until a real lump-sum settlement path
exists.

## Conservation

`CheckConservation` verifies period cash conservation with zero tolerance:

```text
opening_cash + cash_in + reserve_used + bridge_drawn
  = exits_paid + exit_withheld_to_reserve + payouts + bridge_repaid
    + bridge_fees_paid + reserve_refilled + closing_cash
```

The report includes every component, `difference`, and `balanced`. Any
non-zero difference returns `ErrConservationDrift` with the report. `ClosePeriod`
runs the same check before completing and rolls back if it drifts.

## Facility list

`ListBridgeFacilities` returns all bridge facilities ordered by creation time
descending, then id. It requires at least the member role and leaves pagination
metadata unset for now. Pool-specific bridge tranches are already returned by
`GetLiquidityPosition`.

## Scope boundary

The close and cash-impacting liquidity commands post attributed ledger entries
and reconcile ledger `pool_cash`, `reserve_buffer`, and `bridge_payable`
balances with persisted pool/liquidity state. External bridge contracts,
collateral rules (#9), and outbox events remain out of scope.
