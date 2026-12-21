# Collateral primitives

`internal/collateral` owns the `collateral` schema. M3-1 covers collateral
records, immutable valuations, liens, and the pledge/release lifecycle. Default
escalation and pool collateral gate integration follow in later slices of #9.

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

## Scope boundary

M3-1 does not open defaults, execute enforcement or liquidation actions, wire
the real `CollateralGate` into pool early exit/transfer, or post ledger entries.
Those flows land in later slices of #9.
