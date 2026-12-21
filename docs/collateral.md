# Collateral primitives

`internal/collateral` owns the `collateral` schema. M3-1 covers collateral
records, immutable valuations, liens, and the pledge/release lifecycle. M3-2
adds default records, escalation actions, and collateral/lien coupling. Pool
collateral gate integration follows in the next slice of #9.

## Collateral records

`CreateCollateral` registers a collateral record with:

- `quota_id`, `participant_id`, and optional `branch_id` as UUIDs
- non-empty `collateral_type` and optional `description`
- non-negative `appraised_value` with explicit currency and scale
- required `policy_version`
- initial state `PLEDGED` when the initial appraisal is positive, otherwise
  `PENDING_APPRAISAL`

Idempotency uses scope `collateral.create_collateral`. Replaying the same
request returns the stored collateral with `Replayed: true`; changed inputs
with the same key return `ledger.ErrIdempotencyConflict`.

`GetCollateral` returns the collateral and its valuation history ordered by
`valued_at` then id. `ListCollateralsByQuota` returns collaterals for a quota
ordered by creation time and id.

## State machine

`CanTransitionCollateralState` exposes the RFC-0001 collateral states:

```text
NONE -> PENDING_APPRAISAL -> PLEDGED -> RELEASED
PLEDGED -> DEFAULT_TRIGGERED -> ENFORCEMENT -> LIQUIDATED
DEFAULT_TRIGGERED -> PLEDGED (default resolved before enforcement)
ENFORCEMENT -> PLEDGED (default resolved before liquidation)
```

## Valuations

`RecordValuation` appends an immutable valuation row and updates the
collateral's `appraised_value` and `updated_at`:

- `valued_at` is required and stored in UTC
- source is required
- currency and scale must match the collateral
- a positive valuation promotes `PENDING_APPRAISAL` to `PLEDGED`
- revaluation is allowed for `PENDING_APPRAISAL`, `PLEDGED`,
  `DEFAULT_TRIGGERED`, and `ENFORCEMENT`, and rejected for `RELEASED` and
  `LIQUIDATED`
- idempotency uses scope `collateral.record_valuation`

`collateral.valuations` is append-only: the module role has no `UPDATE` or
`DELETE` grant, and a trigger rejects both for every role.

## Liens

`CreateLien` creates an active lien against a `PLEDGED` collateral:

- `pool_id` is a UUID; currency and scale inherit from the collateral
- `priority` and `amount` must be positive
- active lien priority is unique per collateral (partial unique index)
- total active lien amount cannot exceed the appraised value
- idempotency uses scope `collateral.create_lien`

`ReleaseLien` moves an `ACTIVE` lien to `RELEASED` and sets `released_at`;
releasing a non-active lien returns `ErrInvalidTransition`. Idempotency uses
scope `collateral.release_lien`.

`GetLien` and `ListLiens` read liens; list order is priority, creation time,
and id. `collateral.liens` enforces that `released_at` is set exactly when
status is `RELEASED`.

## Release

`ReleaseCollateral` moves `PLEDGED` collateral to `RELEASED` only when no
active liens remain, otherwise it returns `ErrActiveLiens`. Idempotency uses
scope `collateral.release_collateral`. Released collateral rejects new liens and
new valuations.

## Defaults and escalation

`OpenDefault` opens one unresolved default per quota (partial unique index) with
optional `collateral_id`, `missed_amount`, `policy_version`, and reason code
(default `COLLATERAL_DEFAULT`). When collateral is linked:

- it must belong to the quota and match currency/scale
- it must be `PLEDGED`
- it moves to `DEFAULT_TRIGGERED`

Idempotency uses scope `collateral.open_default`. Reopening a quota with an
unresolved default returns `ErrDefaultInProgress`.

`DefaultState` transitions exposed by `CanTransitionDefaultState`:

```text
OPEN -> NOTICE -> RESTRUCTURED -> ENFORCEMENT -> LIQUIDATED -> RESOLVED
OPEN/NOTICE/RESTRUCTURED/ENFORCEMENT/LIQUIDATED -> RESOLVED
```

`RecordDefaultAction` records a DONE action with actor, note, policy version,
reason code, and performed time (defaults to current time when omitted). The
action type drives the default state and collateral coupling:

- `NOTICE`: `OPEN -> NOTICE`
- `RESTRUCTURE`: `OPEN/NOTICE -> RESTRUCTURED`
- `ENFORCEMENT`: `NOTICE/RESTRUCTURED -> ENFORCEMENT`; linked collateral moves
  `DEFAULT_TRIGGERED -> ENFORCEMENT` and active liens become `ENFORCED`
- `LIQUIDATION`: `ENFORCEMENT -> LIQUIDATED`; linked collateral moves to
  `LIQUIDATED` and active liens become `ENFORCED`
- `RESOLUTION`: moves the default to `RESOLVED` with `resolved_at`;
  non-liquidated collateral is restored to `PLEDGED` and enforced liens return
  to `ACTIVE`; liquidated collateral stays `LIQUIDATED`
- `REVALUATION` and `LIEN_HARDENING`: keep the default state and record the
  action in `OPEN`, `NOTICE`, `RESTRUCTURED`, or `ENFORCEMENT`

Default reason codes default to `DEFAULT_ESCALATION`, except `ENFORCEMENT`,
`LIQUIDATED`, and `SETTLED` for the matching action types; callers may supply
an explicit reason code. Idempotency uses scope
`collateral.record_default_action`; actions on `RESOLVED` defaults return
`ErrInvalidTransition`.

`GetDefault` returns a default with its ordered action trail, and
`ListDefaultsByQuota` returns defaults for a quota ordered by opening time and
id.

## Collateral gate

`collateral.NewGate()` implements `pool.CollateralGate` and runs inside pool
command transactions without cross-schema SQL. Lien coverage is the sum of
active lien amounts for the quota's `PLEDGED` collateral in the matching
currency/scale and pool.

- `VerifyDeliveryCollateral`: requires coverage of at least the requested
  accelerated delivery amount and blocks unresolved defaults.
- `VerifyTransferCollateral`: blocks unresolved defaults; for `DELIVERED`
  quotas requires coverage of at least the quota target amount; moves pledged
  collateral `participant_id` to the receiver. Active quota transfers do not
  require coverage.
- `VerifyExitCollateral`: blocks unresolved defaults, active liens on the
  quota's collaterals, and any collateral not in `RELEASED` or `LIQUIDATED`
  state.

Gate failures wrap `ErrCollateralRequired`, `ErrCollateralBlocked`, or
`ErrDefaultInProgress`; pool commands wrap them with
`pool.ErrCollateralNotVerified` and roll back the whole command.

## List reads

- `ListCollaterals` returns collateral headers ordered by creation time
  descending, then id, with an optional `quota_id` filter. Valuation history is
  omitted; call `GetCollateral` for it.
- `ListDefaults` returns defaults ordered by opening time descending, then id,
  with an optional `quota_id` filter. The `actions` list is empty in list
  responses; call `GetDefault` for the ordered action trail.

Both methods require at least the member role and leave pagination metadata
unset for now. Non-empty quota ids must be UUIDs.

## Scope boundary

The collateral gate is wired into pool accelerated delivery, transfer, and
early exit. This slice does not post ledger entries or implement a legal case
workflow.
