# Liquidity primitives

`internal/liquidity` owns the `liquidity` schema. M2-5 covers the liquidity
primitives used by the period-close waterfall: pool reserves, bridge facilities,
bridge tranches, and slip events. The waterfall itself, repayment priority, and
conservation checks follow in M2-6 (#7).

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
`outstanding_amount = principal_amount`, and stamps `opened_at`. Drawing
requires the facility to be `ACTIVE`.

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

## Scope boundary

M2-5 does not choose funding mixes, draw bridge tranches automatically, create
slip events for allocations, move reserve balances, or post ledger cash entries.
Those decisions belong to the period-close waterfall and repayment priority in
M2-6 (#7).
