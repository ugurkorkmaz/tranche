# Ledger core

The ledger module owns the `ledger` schema and provides double-entry posting,
idempotency, reversal, reconciliation, and snapshots through
`internal/ledger`.

## Money

`ledger.Money` stores `Currency`, `Amount int64`, and `Scale int32`. Amounts are
scaled integers at the stated scale. Floating-point types are not allowed in
ledger money code; a unit test parses the package files and fails on `float32`,
`float64`, or float literals.

Currency must be three uppercase letters and scale must be between 0 and 9.
Debit and credit amounts must be non-negative, and integer addition checks for
`int64` overflow.

## Posting transactions

Every transaction needs at least two postings. Each posting has exactly one
positive debit or credit, and total debit must equal total credit. A description
and a non-empty `reason_code` are required. `policy_version` is optional.

```go
result, err := ledger.PostTransaction(ctx, ledgerTx, ledger.PostTransactionInput{
	IdempotencyKey: key,
	TransactionInput: ledger.TransactionInput{
		Description:   "delivery funding",
		Currency:      "TRY",
		Scale:         2,
		PolicyVersion: "v1",
		ReasonCode:    "FUNDED_BY_RESERVE",
		Postings: []ledger.PostingInput{
			{AccountCode: "pool_cash", Debit: 1000},
			{AccountCode: "org_fee_revenue", Credit: 1000},
		},
	},
})
```

`PostTransaction` owns the idempotency claim with scope
`ledger.post_transaction`. The first call posts the transaction and stores its
response in `ledger.idempotency_keys`. A repeated call with the same key and
request returns the stored transaction with `Replayed: true` and adds no rows.
A different request with the same key returns `ledger.ErrIdempotencyConflict`.

Use `ledger.PostTransactionInCommand` when a larger use case already owns an
idempotency claim for another scope, such as `pool.deliver_quota`. The caller
claims `(scope, key)`, posts the ledger transaction with that scope and key, and
completes the claim in the same database transaction.

`ledger.GetTransaction` returns one transaction with its entries and account
codes. `ledger.ListAccounts` returns the seeded chart of accounts.

## Quota payment postings

The pool module posts quota installment payments inside its own idempotent
command transaction. It calls `ledger.PostTransactionInCommand` with scope
`pool.record_payment` and the same idempotency key, and inserts a balanced
transaction with reason code `QUOTA_PAYMENT`:

- Debit `pool_cash` for the installment amount.
- Credit `participant_savings` for the installment amount.

`participant_savings` is a seeded liability account with a credit normal
balance. The original journal rows stay immutable; corrections use the normal
reversal command. The chart of accounts now contains 10 seeded accounts.

## Reversal

`ledger.ReverseTransaction` posts a new balanced transaction with debit and
credit swapped for every entry of the original transaction. The original rows
are not changed. Reversal uses scope `ledger.reverse_transaction` and follows the
same replay and conflict rules. If no reason code is supplied, it uses
`REVERSAL`.

## Reconciliation and snapshots

`ledger.ReconcilePeriod` checks a half-open UTC period `[Start, End)` for one
currency and scale with zero tolerance. It verifies every transaction in the
period and the period debit and credit totals. On any drift it returns
`*ledger.ReconciliationError` with issues that include the account code, period
start, period end, transaction id, and difference. `reconcile` never accepts a
rounding threshold.

`ledger.CreateSnapshot` computes account balances up to `AsOf`, checks that
total debit equals total credit, stores the canonical JSON payload and a SHA-256
checksum in `ledger.snapshots`, and returns the snapshot. Snapshot rows and
journal rows are append-only in the database.

`ledger.ReconcileAll` derives the full `[MIN(occurred_at), MAX(occurred_at)]`
window per currency and scale, runs `ReconcilePeriod` for each bucket, and
returns all reports plus any drift errors. The CLI exposes it as
`tranche verify-ledger` for restore drills and operations checks; see
[docs/recovery.md](./recovery.md).
