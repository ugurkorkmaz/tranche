package simulator_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ugurkorkmaz/tranche/internal/database"
	"github.com/ugurkorkmaz/tranche/internal/simulator"
)

var testDBSequence atomic.Int64

func openSimulatorTestPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	dsn := os.Getenv("TRANCHE_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skipf("TRANCHE_TEST_DATABASE_URL is not set; skipping PostgreSQL integration tests")
	}
	ctx := context.Background()
	adminPool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatalf("create admin pool: %v", err)
	}
	t.Cleanup(adminPool.Close)
	if err := adminPool.Ping(ctx); err != nil {
		t.Fatalf("ping admin pool: %v", err)
	}
	dbName := fmt.Sprintf(
		"tranche_sim_test_%d_%d", time.Now().UnixNano(), testDBSequence.Add(1),
	)
	quoted := pgx.Identifier{dbName}.Sanitize()
	if _, err := adminPool.Exec(ctx, "CREATE DATABASE "+quoted); err != nil {
		t.Fatalf("create test database: %v", err)
	}
	t.Cleanup(func() {
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_, _ = adminPool.Exec(cleanupCtx, `
			SELECT pg_terminate_backend(pid)
			FROM pg_stat_activity
			WHERE datname = $1 AND pid <> pg_backend_pid()`, dbName)
		if _, err := adminPool.Exec(cleanupCtx, "DROP DATABASE IF EXISTS "+quoted); err != nil {
			t.Errorf("drop test database: %v", err)
		}
	})
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatalf("parse test database URL: %v", err)
	}
	cfg.ConnConfig.Database = dbName
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatalf("create test pool: %v", err)
	}
	t.Cleanup(pool.Close)
	if err := pool.Ping(ctx); err != nil {
		t.Fatalf("ping test pool: %v", err)
	}
	if _, err := database.Migrate(ctx, pool); err != nil {
		t.Fatalf("run migrations: %v", err)
	}
	return pool
}

func TestRunIsDeterministicForFixedSeed(t *testing.T) {
	ctx := context.Background()
	poolA := openSimulatorTestPool(t)
	poolB := openSimulatorTestPool(t)
	options := simulator.DefaultOptions(simulator.ScenarioBaseline, 42)
	options.Periods = 4

	reportA, err := simulator.Run(ctx, poolA, options)
	if err != nil {
		t.Fatalf("run A: %v", err)
	}
	reportB, err := simulator.Run(ctx, poolB, options)
	if err != nil {
		t.Fatalf("run B: %v", err)
	}
	if reportA.Fingerprint == "" || reportA.Fingerprint != reportB.Fingerprint {
		t.Fatalf("fingerprints differ: A=%s B=%s", reportA.Fingerprint, reportB.Fingerprint)
	}
	normalizedA := reportA
	normalizedB := reportB
	normalizedA.SimRunID = ""
	normalizedB.SimRunID = ""
	if !reflect.DeepEqual(normalizedA, normalizedB) {
		t.Fatalf("reports differ for same seed:\nA=%+v\nB=%+v", normalizedA, normalizedB)
	}

	// A second run on the same database must not collide with prior
	// idempotency keys and must produce the same deterministic fingerprint.
	reportC, err := simulator.Run(ctx, poolA, options)
	if err != nil {
		t.Fatalf("run C on same database: %v", err)
	}
	if reportC.Fingerprint != reportA.Fingerprint {
		t.Fatalf("same-database fingerprint = %s, want %s", reportC.Fingerprint, reportA.Fingerprint)
	}
	if reportC.SimRunID == reportA.SimRunID {
		t.Fatalf("same-database run reused sim run id %s", reportC.SimRunID)
	}
}

func TestScenariosPassPeriodInvariants(t *testing.T) {
	ctx := context.Background()
	db := openSimulatorTestPool(t)

	cases := []struct {
		name       string
		scenario   string
		seed       int64
		periods    int32
		assertions func(t *testing.T, report simulator.Report)
	}{
		{
			name:     "baseline",
			scenario: simulator.ScenarioBaseline,
			seed:     42,
			periods:  4,
			assertions: func(t *testing.T, report simulator.Report) {
				if report.Totals.Payments != 24 {
					t.Errorf("payments = %d, want 24", report.Totals.Payments)
				}
				if report.Totals.Allocations != 1 || report.Totals.Draws != 1 {
					t.Errorf("allocations/draws = %d/%d, want 1/1", report.Totals.Allocations, report.Totals.Draws)
				}
				if report.Totals.Payouts <= 0 || report.Totals.BridgeDrawn <= 0 {
					t.Errorf("payouts/bridge_drawn = %d/%d, want positive", report.Totals.Payouts, report.Totals.BridgeDrawn)
				}
			},
		},
		{
			name:     "delay_wave",
			scenario: simulator.ScenarioDelayWave,
			seed:     9,
			periods:  4,
			assertions: func(t *testing.T, report simulator.Report) {
				if report.Totals.DelayedPayments != 1 {
					t.Errorf("delayed payments = %d, want 1", report.Totals.DelayedPayments)
				}
				if report.Totals.Payments != 23 {
					t.Errorf("payments = %d, want 23", report.Totals.Payments)
				}
			},
		},
		{
			name:     "early_exit",
			scenario: simulator.ScenarioEarlyExit,
			seed:     11,
			periods:  4,
			assertions: func(t *testing.T, report simulator.Report) {
				if report.Totals.EarlyExits != 1 || report.Totals.ExitsPaid <= 0 {
					t.Errorf("early exits/exits_paid = %d/%d, want 1/positive",
						report.Totals.EarlyExits, report.Totals.ExitsPaid)
				}
				if report.Totals.Payments != 21 {
					t.Errorf("payments = %d, want 21", report.Totals.Payments)
				}
			},
		},
		{
			name:     "transfer_revision",
			scenario: simulator.ScenarioTransferRevision,
			seed:     13,
			periods:  4,
			assertions: func(t *testing.T, report simulator.Report) {
				if report.Totals.Transfers != 1 || report.Totals.Revisions != 1 {
					t.Errorf("transfers/revisions = %d/%d, want 1/1",
						report.Totals.Transfers, report.Totals.Revisions)
				}
				if report.Totals.Payments != 24 {
					t.Errorf("payments = %d, want 24", report.Totals.Payments)
				}
			},
		},
		{
			name:     "stress",
			scenario: simulator.ScenarioStress,
			seed:     17,
			periods:  4,
			assertions: func(t *testing.T, report simulator.Report) {
				if report.Totals.EarlyExits != 1 || report.Totals.Transfers != 1 ||
					report.Totals.Revisions != 1 || report.Totals.DelayedPayments != 2 {
					t.Errorf("event totals = %+v", report.Totals)
				}
				if report.Totals.Allocations != 2 || report.Totals.Draws != 2 {
					t.Errorf("allocations/draws = %d/%d, want 2/2",
						report.Totals.Allocations, report.Totals.Draws)
				}
				if report.Totals.Payouts <= 0 || report.Totals.BridgeDrawn <= 0 {
					t.Errorf("payouts/bridge_drawn = %d/%d, want positive",
						report.Totals.Payouts, report.Totals.BridgeDrawn)
				}
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			options := simulator.DefaultOptions(tc.scenario, tc.seed)
			options.Periods = tc.periods
			report, err := simulator.Run(ctx, db, options)
			if err != nil {
				t.Fatalf("run %s: %v", tc.scenario, err)
			}
			if len(report.PeriodResults) != int(tc.periods) {
				t.Fatalf("period results len = %d, want %d", len(report.PeriodResults), tc.periods)
			}
			for _, period := range report.PeriodResults {
				if !period.ConservationBalanced || !period.LedgerBalanced || !period.IdempotencyVerified {
					t.Errorf("period %d invariants = %+v", period.Period, period)
				}
			}
			if report.Fingerprint == "" {
				t.Error("fingerprint is empty")
			}
			tc.assertions(t, report)
		})
	}
}

func TestFailedInvariantStopsRunWithPeriodAndAccount(t *testing.T) {
	ctx := context.Background()
	db := openSimulatorTestPool(t)

	// Inject an unbalanced ledger transaction inside the period 2 window
	// (2030-02-01 to 2030-03-01) to simulate reconciliation drift.
	tx, err := db.Begin(ctx)
	if err != nil {
		t.Fatalf("begin tamper tx: %v", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var accountID string
	if err := tx.QueryRow(ctx, `SELECT id::text FROM ledger.accounts WHERE code = 'pool_cash'`).Scan(&accountID); err != nil {
		t.Fatalf("load pool_cash account: %v", err)
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO ledger.idempotency_keys (
			scope, idempotency_key, request_hash, response_status, completed_at
		)
		VALUES ('test.tamper', 'tamper-1', '\x01'::bytea, 201, now())`); err != nil {
		t.Fatalf("insert tamper idempotency key: %v", err)
	}
	var transactionID string
	if err := tx.QueryRow(ctx, `
		INSERT INTO ledger.transactions (
			idempotency_scope, idempotency_key, description, currency,
			amount_scale, reason_code, occurred_at
		)
		VALUES (
			'test.tamper', 'tamper-1', 'tamper transaction', 'TRY',
			2, 'TEST', '2030-02-10T00:00:00Z'
		)
		RETURNING id::text`).Scan(&transactionID); err != nil {
		t.Fatalf("insert tamper transaction: %v", err)
	}
	if _, err := tx.Exec(ctx, `ALTER TABLE ledger.entries DISABLE TRIGGER entries_balanced`); err != nil {
		t.Fatalf("disable balance trigger: %v", err)
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO ledger.entries (
			transaction_id, account_id, entry_no, debit, credit, currency, amount_scale
		)
		VALUES ($1::uuid, $2::uuid, 1, 1000, 0, 'TRY', 2)`, transactionID, accountID); err != nil {
		t.Fatalf("insert unbalanced entry: %v", err)
	}
	if _, err := tx.Exec(ctx, `ALTER TABLE ledger.entries ENABLE TRIGGER entries_balanced`); err != nil {
		t.Fatalf("enable balance trigger: %v", err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatalf("commit tamper transaction: %v", err)
	}

	options := simulator.DefaultOptions(simulator.ScenarioBaseline, 42)
	options.Periods = 4
	report, err := simulator.Run(ctx, db, options)
	if !errors.Is(err, simulator.ErrInvariantFailed) {
		t.Fatalf("run error = %v, want ErrInvariantFailed", err)
	}
	var failure *simulator.InvariantFailure
	if !errors.As(err, &failure) {
		t.Fatalf("run error = %v, want InvariantFailure", err)
	}
	if failure.Period != 2 || failure.Check != "ledger_balance" || failure.Account != "pool_cash" {
		t.Errorf("invariant failure = %+v, want period 2 ledger_balance on pool_cash", failure)
	}
	if !strings.Contains(err.Error(), "period 2") || !strings.Contains(err.Error(), "pool_cash") {
		t.Errorf("error text = %q, want period and account", err.Error())
	}
	if len(report.PeriodResults) != 2 {
		t.Errorf("completed period results = %d, want 2 (stopped at failure)", len(report.PeriodResults))
	}
	if report.PeriodResults[0].LedgerBalanced != true || report.PeriodResults[1].LedgerBalanced != false {
		t.Errorf("period ledger flags = %+v", report.PeriodResults)
	}
	if report.Fingerprint != "" {
		t.Errorf("failed run fingerprint = %q, want empty", report.Fingerprint)
	}

	var status string
	var invariantReport []byte
	if err := db.QueryRow(ctx, `
		SELECT status, invariant_report
		FROM runtime.sim_runs
		WHERE id = $1::uuid`, report.SimRunID).Scan(&status, &invariantReport); err != nil {
		t.Fatalf("load failed sim run: %v", err)
	}
	if status != "FAILED" {
		t.Errorf("sim run status = %s, want FAILED", status)
	}
	var payload map[string]any
	if err := json.Unmarshal(invariantReport, &payload); err != nil {
		t.Fatalf("decode failed invariant report: %v", err)
	}
	if payload["failed"] != true {
		t.Errorf("failed invariant report = %s", invariantReport)
	}
}

func TestValidationAndEnvironmentGate(t *testing.T) {
	ctx := context.Background()
	db := openSimulatorTestPool(t)

	bad := simulator.DefaultOptions("unknown", 1)
	if _, err := simulator.Run(ctx, db, bad); !errors.Is(err, simulator.ErrInvalidOptions) {
		t.Fatalf("unknown scenario error = %v, want ErrInvalidOptions", err)
	}
	bad = simulator.DefaultOptions(simulator.ScenarioBaseline, 1)
	bad.Periods = -1
	if _, err := simulator.Run(ctx, db, bad); !errors.Is(err, simulator.ErrInvalidOptions) {
		t.Fatalf("negative periods error = %v, want ErrInvalidOptions", err)
	}

	env := func(values map[string]string) func(string) string {
		return func(key string) string { return values[key] }
	}
	if _, err := simulator.DatabaseURLFromEnv(env(map[string]string{})); !errors.Is(err, simulator.ErrSimulatorDisabled) {
		t.Fatalf("missing demo mode error = %v, want ErrSimulatorDisabled", err)
	}
	if _, err := simulator.DatabaseURLFromEnv(env(map[string]string{
		simulator.EnvDemoMode:       "false",
		simulator.EnvSimDatabaseURL: "postgres://postgres:postgres@localhost:5432/sim?sslmode=disable",
	})); !errors.Is(err, simulator.ErrSimulatorDisabled) {
		t.Fatalf("demo mode false error = %v, want ErrSimulatorDisabled", err)
	}
	if _, err := simulator.DatabaseURLFromEnv(env(map[string]string{
		simulator.EnvDemoMode: "true",
	})); !errors.Is(err, simulator.ErrSimulatorDatabaseNotIsolated) {
		t.Fatalf("missing sim database error = %v, want ErrSimulatorDatabaseNotIsolated", err)
	}
	if _, err := simulator.DatabaseURLFromEnv(env(map[string]string{
		simulator.EnvDemoMode:       "true",
		simulator.EnvSimDatabaseURL: "postgres://postgres:postgres@localhost:5432/tranche?sslmode=disable",
		simulator.EnvDatabaseURL:    "postgres://postgres:postgres@localhost:5432/tranche",
	})); !errors.Is(err, simulator.ErrSimulatorDatabaseNotIsolated) {
		t.Fatalf("same database error = %v, want ErrSimulatorDatabaseNotIsolated", err)
	}
	simURL := "postgres://postgres:postgres@localhost:5432/tranche_sim?sslmode=disable"
	resolved, err := simulator.DatabaseURLFromEnv(env(map[string]string{
		simulator.EnvDemoMode:       "true",
		simulator.EnvSimDatabaseURL: simURL,
		simulator.EnvDatabaseURL:    "postgres://postgres:postgres@localhost:5432/tranche?sslmode=disable",
	}))
	if err != nil || resolved != simURL {
		t.Fatalf("valid environment resolved %q err=%v", resolved, err)
	}
}
