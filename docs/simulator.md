# Simulator and demo runner

`internal/simulator` is the deterministic demo-data generator, scenario runner,
and invariant checker. It writes only to an isolated simulation database and is
disabled outside demo mode.

## Safety gate and isolation

The simulator engine runs through two entry points:

- `tranche simulate` CLI for single built-in or campaign-driven runs against
  `TRANCHE_SIM_DATABASE_URL`.
- Demo-only `RuntimeService.RunCampaignStudio` (`POST
  /v1/simulation-studio/runs`), which loads catalog campaigns from the main
  database and runs campaign × scenario comparisons against the isolated
  simulation database configured on the API server (`TRANCHE_SIM_DATABASE_URL`
  with `TRANCHE_DEMO_MODE=true`). The server migrates the isolated database on
  startup, stores studio runs in that database's `runtime.sim_runs`, and never
  writes simulator runs to the main database. Reusing an idempotency key
  returns the stored comparison; changed inputs conflict.

CLI usage:

```sh
TRANCHE_DEMO_MODE=true \
TRANCHE_SIM_DATABASE_URL='postgres://postgres:postgres@localhost:5432/tranche_sim?sslmode=disable' \
go run ./cmd/tranche simulate -scenario baseline -seed 42 -periods 6
```

`tranche simulate` applies migrations to the simulation database and prints a
JSON report. Before connecting it resolves configuration with
`simulator.DatabaseURLFromEnv`:

- `TRANCHE_DEMO_MODE` must be `true`; otherwise it fails with
  `ErrSimulatorDisabled`.
- `TRANCHE_SIM_DATABASE_URL` is required.
- `TRANCHE_SIM_DATABASE_URL` must not point at the same host, port, and database
  as `TRANCHE_DATABASE_URL` or `TRANCHE_MIGRATION_DATABASE_URL`; otherwise it
  fails with `ErrSimulatorDatabaseNotIsolated`.
- Public simulation-run RPCs (`CreateSimRun`, `StartSimRun`, `FinishSimRun`,
  `GetSimRun`, `RunCampaignStudio`) require demo mode and return
  `PERMISSION_DENIED` / `DEMO_MODE_DISABLED` otherwise. Studio returns
  `FAILED_PRECONDITION` / `SIMULATION_UNAVAILABLE` when the isolated simulation
  database is not configured.

No real participant data is accepted or generated.

## Campaign-driven runs

`Options.Campaign` (or `RunCampaignStudio`) replaces the fixed demo profile
parameters with a catalog campaign:

- one synthetic quota per participant with the campaign term, installment,
  target amount, target period, delivery strategy, and policy version
- campaign reserve target, bridge cap/fee (zero bridge cap creates a
  non-borrowable marker so another run's facility cannot leak into the result)
- early-exit, transfer, and revision events are suppressed when the campaign
  disallows them

Delivery strategy handling in the scenario engine:

- `LOTTERY`: seeded draw and lottery allocation plan
- `SEQUENTIAL`: deterministic quota order with sequential condition
- `SPLIT`: one slice per period until `split_count` funded slices complete the
  quota
- `ACCELERATED` / `REVISED`: deterministic sequential eligibility proxy with
  accelerated/revised allocation reason and condition (signed policy rules are
  not evaluated in the studio; use policies in pool commands for guarded
  production decisions)

The report includes `campaign_code`, `campaign_name`, `product_type`,
`currency`, and `scale`; fingerprints remain deterministic for the same campaign
and options.

## Deterministic profiles and scenarios

Profiles are generated from `seed` with an integer-only SplitMix64 PRNG:
synthetic participant names and deterministic UUIDs, quota numbers
`SIM-Q-001...`, and rotating 24/60/120 month groups with fixed installment and
target amounts. The same seed always produces the same profile sequence, event
sequence, period closes, totals, and report `fingerprint`. Database-generated
UUIDs are not part of the fingerprint.

Built-in scenarios (`ScenarioNames`):

- `baseline`: regular payments and one lottery delivery in period 2.
- `delay_wave`: the highest-risk profile is marked `DELINQUENT` and misses its
  period 2 payment, then resumes paying in period 3.
- `early_exit`: the lowest-risk non-delayed profile pays period 1, requests a
  lump-sum early exit in period 2, and its principal is paid out in the period 2
  close.
- `transfer_revision`: one quota is revised for period 2 (target and term
  increase with the same installment) and another is transferred to a
  deterministic recipient.
- `stress`: combines a two-period delay wave, early exit, transfer, revision,
  and deliveries in periods 2 and 3.

Each scenario creates its pool, active quotas, reserve target, and bridge
facility through the normal domain modules. Period closures include regular
payments, selected delivery allocations, bridge draws/repayments, reserve
usage/refill, and exits paid.

## Period invariants

After every period close the simulator verifies:

1. **Conservation**: the period-close conservation report must be balanced with
   zero difference (`pool_cash` is reported as the account on failure).
2. **Ledger balance**: `ledger.ReconcilePeriod` reconciles all ledger
   transactions inside the period's UTC window with zero tolerance.
3. **Idempotency**: the period's first payment and the close command are
   replayed with their original idempotency keys and must return the stored
   result with `Replayed: true` and no duplicate effect.

A failed check stops the scenario immediately. The returned
`*simulator.InvariantFailure` carries the period, check name, account (when
applicable), and detail; its error text prints the period and account. The
`runtime.sim_runs` row is finished as `FAILED` with the failure JSON. Successful
runs finish as `COMPLETED` with the full deterministic report and fingerprint.
