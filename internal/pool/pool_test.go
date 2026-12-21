package pool_test

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ugurkorkmaz/tranche/internal/database"
	"github.com/ugurkorkmaz/tranche/internal/ledger"
	"github.com/ugurkorkmaz/tranche/internal/pool"
)

const (
	testPoolBranch = "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa"
	testQuotaOne   = "11111111-1111-1111-1111-111111111111"
)

func TestPoolFoundation(t *testing.T) {
	poolDB, _ := openPoolTestPool(t)
	ctx := context.Background()

	createPoolInput := pool.CreatePoolInput{
		IdempotencyKey:   "create-pool-1",
		Code:             "POOL-2030",
		Name:             "Savings pool 2030",
		Currency:         "TRY",
		Scale:            2,
		DeliveryStrategy: pool.DeliveryStrategySequential,
		BranchID:         testPoolBranch,
		PolicyVersion:    "v1",
		StartsOn:         "2030-01-31",
		EndsOn:           "2031-01-31",
	}

	var mainPool pool.Pool
	t.Run("create pool and replay", func(t *testing.T) {
		err := database.WithTx(ctx, poolDB, func(tx *database.Tx) error {
			var err error
			mainPool, err = pool.CreatePool(ctx, tx, createPoolInput)
			return err
		})
		if err != nil {
			t.Fatalf("create pool: %v", err)
		}
		if mainPool.ID == "" || mainPool.Code != createPoolInput.Code ||
			mainPool.Status != pool.PoolStatusDraft || mainPool.Currency != "TRY" || mainPool.Scale != 2 {
			t.Fatalf("created pool = %+v, want draft pool", mainPool)
		}
		if mainPool.BranchID != testPoolBranch || mainPool.StartsOn != "2030-01-31" || mainPool.EndsOn != "2031-01-31" {
			t.Errorf("pool branch/dates = %+v", mainPool)
		}

		var replay pool.Pool
		err = database.WithTx(ctx, poolDB, func(tx *database.Tx) error {
			var err error
			replay, err = pool.CreatePool(ctx, tx, createPoolInput)
			return err
		})
		if err != nil {
			t.Fatalf("replay create pool: %v", err)
		}
		if !replay.Replayed || replay.ID != mainPool.ID {
			t.Errorf("replay pool = %+v, want same id marked replayed", replay)
		}
		assertPoolCount(t, ctx, poolDB, "pools after replay", 1, `SELECT count(*) FROM pool.pools`)

		conflicting := createPoolInput
		conflicting.Name = "Different pool name"
		err = database.WithTx(ctx, poolDB, func(tx *database.Tx) error {
			_, err := pool.CreatePool(ctx, tx, conflicting)
			return err
		})
		if !errors.Is(err, ledger.ErrIdempotencyConflict) {
			t.Fatalf("conflicting pool error = %v, want ErrIdempotencyConflict", err)
		}

		duplicate := createPoolInput
		duplicate.IdempotencyKey = "create-pool-duplicate"
		err = database.WithTx(ctx, poolDB, func(tx *database.Tx) error {
			_, err := pool.CreatePool(ctx, tx, duplicate)
			return err
		})
		if !errors.Is(err, pool.ErrPoolExists) {
			t.Fatalf("duplicate pool error = %v, want ErrPoolExists", err)
		}
		assertPoolCount(t, ctx, poolDB, "duplicate pool idempotency key", 0,
			`SELECT count(*) FROM ledger.idempotency_keys WHERE scope = $1 AND idempotency_key = $2`,
			pool.ScopeCreatePool, "create-pool-duplicate")

		badCases := []pool.CreatePoolInput{
			{IdempotencyKey: "bad-1", Code: "C1", Name: "N", Currency: "try", Scale: 2, DeliveryStrategy: pool.DeliveryStrategySequential, PolicyVersion: "v1"},
			{IdempotencyKey: "bad-2", Code: "C1", Name: "N", Currency: "TRY", Scale: 10, DeliveryStrategy: pool.DeliveryStrategySequential, PolicyVersion: "v1"},
			{IdempotencyKey: "bad-3", Code: "C1", Name: "N", Currency: "TRY", Scale: 2, DeliveryStrategy: "RANDOM", PolicyVersion: "v1"},
			{IdempotencyKey: "bad-4", Code: "C1", Name: "N", Currency: "TRY", Scale: 2, DeliveryStrategy: pool.DeliveryStrategySequential, PolicyVersion: "v1", BranchID: "not-a-uuid"},
			{IdempotencyKey: "bad-5", Code: "C1", Name: "N", Currency: "TRY", Scale: 2, DeliveryStrategy: pool.DeliveryStrategySequential, PolicyVersion: "v1", StartsOn: "2030/01/01"},
			{IdempotencyKey: "bad-6", Code: "C1", Name: "N", Currency: "TRY", Scale: 2, DeliveryStrategy: pool.DeliveryStrategySequential, PolicyVersion: "v1", StartsOn: "2030-02-01", EndsOn: "2030-01-01"},
		}
		for _, bad := range badCases {
			err = database.WithTx(ctx, poolDB, func(tx *database.Tx) error {
				_, err := pool.CreatePool(ctx, tx, bad)
				return err
			})
			if !errors.Is(err, pool.ErrInvalidInput) {
				t.Errorf("bad pool input %s error = %v, want ErrInvalidInput", bad.IdempotencyKey, err)
			}
		}

		var loaded pool.Pool
		err = database.WithTx(ctx, poolDB, func(tx *database.Tx) error {
			var err error
			loaded, err = pool.GetPool(ctx, tx, mainPool.ID)
			return err
		})
		if err != nil {
			t.Fatalf("get pool: %v", err)
		}
		if loaded.ID != mainPool.ID || loaded.Code != mainPool.Code {
			t.Errorf("loaded pool = %+v, want matching pool", loaded)
		}

		err = database.WithTx(ctx, poolDB, func(tx *database.Tx) error {
			_, err := pool.GetPool(ctx, tx, "00000000-0000-0000-0000-000000000000")
			return err
		})
		if !errors.Is(err, pool.ErrPoolNotFound) {
			t.Fatalf("missing pool error = %v, want ErrPoolNotFound", err)
		}
	})

	var draftPool, closedPool pool.Pool
	t.Run("pool lifecycle and closed pool", func(t *testing.T) {
		closedInput := createPoolInput
		closedInput.IdempotencyKey = "create-pool-closed"
		closedInput.Code = "POOL-CLOSED"
		closedInput.Name = "Closed pool"
		err := database.WithTx(ctx, poolDB, func(tx *database.Tx) error {
			var err error
			closedPool, err = pool.CreatePool(ctx, tx, closedInput)
			return err
		})
		if err != nil {
			t.Fatalf("create closed pool: %v", err)
		}

		draftInput := createPoolInput
		draftInput.IdempotencyKey = "create-pool-draft"
		draftInput.Code = "POOL-DRAFT"
		draftInput.Name = "Draft pool"
		err = database.WithTx(ctx, poolDB, func(tx *database.Tx) error {
			var err error
			draftPool, err = pool.CreatePool(ctx, tx, draftInput)
			return err
		})
		if err != nil {
			t.Fatalf("create draft pool: %v", err)
		}

		var activated pool.Pool
		err = database.WithTx(ctx, poolDB, func(tx *database.Tx) error {
			var err error
			activated, err = pool.ActivatePool(ctx, tx, pool.PoolActionInput{
				IdempotencyKey: "activate-main",
				PoolID:         mainPool.ID,
			})
			return err
		})
		if err != nil {
			t.Fatalf("activate main pool: %v", err)
		}
		if activated.Status != pool.PoolStatusActive {
			t.Errorf("activated status = %s, want ACTIVE", activated.Status)
		}

		err = database.WithTx(ctx, poolDB, func(tx *database.Tx) error {
			replay, err := pool.ActivatePool(ctx, tx, pool.PoolActionInput{
				IdempotencyKey: "activate-main",
				PoolID:         mainPool.ID,
			})
			if err != nil {
				return err
			}
			if !replay.Replayed || replay.Status != pool.PoolStatusActive {
				return fmt.Errorf("activate replay = %+v, want active replay", replay)
			}
			return nil
		})
		if err != nil {
			t.Fatalf("replay activate pool: %v", err)
		}

		err = database.WithTx(ctx, poolDB, func(tx *database.Tx) error {
			_, err := pool.ClosePool(ctx, tx, pool.PoolActionInput{
				IdempotencyKey: "close-draft",
				PoolID:         draftPool.ID,
			})
			return err
		})
		if !errors.Is(err, pool.ErrInvalidTransition) {
			t.Fatalf("close draft error = %v, want ErrInvalidTransition", err)
		}

		err = database.WithTx(ctx, poolDB, func(tx *database.Tx) error {
			_, err := pool.ActivatePool(ctx, tx, pool.PoolActionInput{
				IdempotencyKey: "activate-closed",
				PoolID:         closedPool.ID,
			})
			return err
		})
		if err != nil {
			t.Fatalf("activate target pool: %v", err)
		}
		err = database.WithTx(ctx, poolDB, func(tx *database.Tx) error {
			closed, err := pool.ClosePool(ctx, tx, pool.PoolActionInput{
				IdempotencyKey: "close-target",
				PoolID:         closedPool.ID,
			})
			if err != nil {
				return err
			}
			if closed.Status != pool.PoolStatusClosed {
				return fmt.Errorf("closed status = %s, want CLOSED", closed.Status)
			}
			return nil
		})
		if err != nil {
			t.Fatalf("close pool: %v", err)
		}
	})

	var quota pool.Quota
	t.Run("create quota and schedules", func(t *testing.T) {
		draftQuota := pool.CreateQuotaInput{
			IdempotencyKey:    "quota-draft",
			PoolID:            draftPool.ID,
			QuotaNo:           "D-1",
			ParticipantID:     testQuotaOne,
			TargetAmount:      12000,
			InstallmentAmount: 1000,
			InstallmentCount:  12,
			TargetPeriod:      3,
		}
		err := database.WithTx(ctx, poolDB, func(tx *database.Tx) error {
			_, err := pool.CreateQuota(ctx, tx, draftQuota)
			return err
		})
		if !errors.Is(err, pool.ErrPoolNotActive) {
			t.Fatalf("draft pool quota error = %v, want ErrPoolNotActive", err)
		}
		assertPoolCount(t, ctx, poolDB, "draft pool quota idempotency key", 0,
			`SELECT count(*) FROM ledger.idempotency_keys WHERE scope = $1 AND idempotency_key = $2`,
			pool.ScopeCreateQuota, "quota-draft")

		closedQuota := draftQuota
		closedQuota.IdempotencyKey = "quota-closed"
		closedQuota.PoolID = closedPool.ID
		err = database.WithTx(ctx, poolDB, func(tx *database.Tx) error {
			_, err := pool.CreateQuota(ctx, tx, closedQuota)
			return err
		})
		if !errors.Is(err, pool.ErrPoolNotActive) {
			t.Fatalf("closed pool quota error = %v, want ErrPoolNotActive", err)
		}

		input := pool.CreateQuotaInput{
			IdempotencyKey:    "quota-1",
			PoolID:            mainPool.ID,
			QuotaNo:           "Q-001",
			ParticipantID:     testQuotaOne,
			TargetAmount:      12000,
			InstallmentAmount: 1000,
			InstallmentCount:  12,
			TargetPeriod:      3,
		}
		err = database.WithTx(ctx, poolDB, func(tx *database.Tx) error {
			var err error
			quota, err = pool.CreateQuota(ctx, tx, input)
			return err
		})
		if err != nil {
			t.Fatalf("create quota: %v", err)
		}
		if quota.ID == "" || quota.State != pool.QuotaStatePending || quota.PaidAmount != 0 ||
			quota.TargetAmount != 12000 || quota.InstallmentAmount != 1000 ||
			quota.Currency != "TRY" || quota.Scale != 2 {
			t.Fatalf("created quota = %+v, want pending quota", quota)
		}
		if quota.DeliveryStrategy != pool.DeliveryStrategySequential ||
			quota.PolicyVersion != "v1" || quota.BranchID != testPoolBranch {
			t.Errorf("quota inherited fields = %+v", quota)
		}

		var replay pool.Quota
		err = database.WithTx(ctx, poolDB, func(tx *database.Tx) error {
			var err error
			replay, err = pool.CreateQuota(ctx, tx, input)
			return err
		})
		if err != nil {
			t.Fatalf("replay quota: %v", err)
		}
		if !replay.Replayed || replay.ID != quota.ID {
			t.Errorf("quota replay = %+v, want same id marked replayed", replay)
		}
		assertPoolCount(t, ctx, poolDB, "quotas after replay", 1,
			`SELECT count(*) FROM pool.quotas WHERE pool_id = $1::uuid`, mainPool.ID)
		assertPoolCount(t, ctx, poolDB, "schedules after replay", 12,
			`SELECT count(*) FROM pool.schedules WHERE quota_id = $1::uuid`, quota.ID)

		var schedules []pool.Schedule
		err = database.WithTx(ctx, poolDB, func(tx *database.Tx) error {
			var err error
			schedules, err = pool.ListSchedules(ctx, tx, quota.ID)
			return err
		})
		if err != nil {
			t.Fatalf("list schedules: %v", err)
		}
		if len(schedules) != 12 {
			t.Fatalf("schedule count = %d, want 12", len(schedules))
		}
		wantDue := []string{"2030-01-31", "2030-02-28", "2030-03-31", "2030-04-30"}
		var total int64
		for i, schedule := range schedules {
			if schedule.PeriodNo != int32(i+1) || schedule.Amount != 1000 ||
				schedule.Currency != "TRY" || schedule.Scale != 2 || schedule.Status != "PLANNED" {
				t.Errorf("schedule %d = %+v", i+1, schedule)
			}
			if i < len(wantDue) && schedule.DueOn != wantDue[i] {
				t.Errorf("schedule %d due_on = %s, want %s", i+1, schedule.DueOn, wantDue[i])
			}
			total += schedule.Amount
		}
		if total != 12000 {
			t.Errorf("schedule total = %d, want 12000", total)
		}

		conflicting := input
		conflicting.QuotaNo = "Q-DIFFERENT"
		err = database.WithTx(ctx, poolDB, func(tx *database.Tx) error {
			_, err := pool.CreateQuota(ctx, tx, conflicting)
			return err
		})
		if !errors.Is(err, ledger.ErrIdempotencyConflict) {
			t.Fatalf("conflicting quota error = %v, want ErrIdempotencyConflict", err)
		}

		duplicate := input
		duplicate.IdempotencyKey = "quota-duplicate"
		err = database.WithTx(ctx, poolDB, func(tx *database.Tx) error {
			_, err := pool.CreateQuota(ctx, tx, duplicate)
			return err
		})
		if !errors.Is(err, pool.ErrQuotaExists) {
			t.Fatalf("duplicate quota error = %v, want ErrQuotaExists", err)
		}
		assertPoolCount(t, ctx, poolDB, "schedules after duplicate quota", 12,
			`SELECT count(*) FROM pool.schedules WHERE quota_id = $1::uuid`, quota.ID)
		assertPoolCount(t, ctx, poolDB, "duplicate quota idempotency key", 0,
			`SELECT count(*) FROM ledger.idempotency_keys WHERE scope = $1 AND idempotency_key = $2`,
			pool.ScopeCreateQuota, "quota-duplicate")

		badMath := input
		badMath.IdempotencyKey = "quota-bad-math"
		badMath.QuotaNo = "Q-BADMATH"
		badMath.InstallmentAmount = 1100
		err = database.WithTx(ctx, poolDB, func(tx *database.Tx) error {
			_, err := pool.CreateQuota(ctx, tx, badMath)
			return err
		})
		if !errors.Is(err, pool.ErrInvalidQuotaSchedule) {
			t.Fatalf("bad schedule math error = %v, want ErrInvalidQuotaSchedule", err)
		}
		assertPoolCount(t, ctx, poolDB, "bad math idempotency key", 0,
			`SELECT count(*) FROM ledger.idempotency_keys WHERE scope = $1 AND idempotency_key = $2`,
			pool.ScopeCreateQuota, "quota-bad-math")

		overflow := input
		overflow.IdempotencyKey = "quota-overflow"
		overflow.QuotaNo = "Q-OVERFLOW"
		overflow.InstallmentAmount = math.MaxInt64
		overflow.InstallmentCount = 2
		overflow.TargetAmount = 1
		err = database.WithTx(ctx, poolDB, func(tx *database.Tx) error {
			_, err := pool.CreateQuota(ctx, tx, overflow)
			return err
		})
		if !errors.Is(err, pool.ErrInvalidQuotaSchedule) {
			t.Fatalf("overflow schedule error = %v, want ErrInvalidQuotaSchedule", err)
		}

		missingPool := input
		missingPool.IdempotencyKey = "quota-missing-pool"
		missingPool.QuotaNo = "Q-MISSING"
		missingPool.PoolID = "00000000-0000-0000-0000-000000000000"
		err = database.WithTx(ctx, poolDB, func(tx *database.Tx) error {
			_, err := pool.CreateQuota(ctx, tx, missingPool)
			return err
		})
		if !errors.Is(err, pool.ErrPoolNotFound) {
			t.Fatalf("missing pool quota error = %v, want ErrPoolNotFound", err)
		}
		assertPoolCount(t, ctx, poolDB, "missing pool idempotency key", 0,
			`SELECT count(*) FROM ledger.idempotency_keys WHERE scope = $1 AND idempotency_key = $2`,
			pool.ScopeCreateQuota, "quota-missing-pool")

		var loaded pool.Quota
		err = database.WithTx(ctx, poolDB, func(tx *database.Tx) error {
			var err error
			loaded, err = pool.GetQuota(ctx, tx, quota.ID)
			return err
		})
		if err != nil {
			t.Fatalf("get quota: %v", err)
		}
		if loaded.ID != quota.ID || loaded.QuotaNo != quota.QuotaNo {
			t.Errorf("loaded quota = %+v, want matching quota", loaded)
		}

		err = database.WithTx(ctx, poolDB, func(tx *database.Tx) error {
			_, err := pool.GetQuota(ctx, tx, "00000000-0000-0000-0000-000000000000")
			return err
		})
		if !errors.Is(err, pool.ErrQuotaNotFound) {
			t.Fatalf("missing quota error = %v, want ErrQuotaNotFound", err)
		}
		err = database.WithTx(ctx, poolDB, func(tx *database.Tx) error {
			_, err := pool.ListSchedules(ctx, tx, "00000000-0000-0000-0000-000000000000")
			return err
		})
		if !errors.Is(err, pool.ErrQuotaNotFound) {
			t.Fatalf("missing quota schedules error = %v, want ErrQuotaNotFound", err)
		}
	})
}

func TestPoolStateTransitions(t *testing.T) {
	poolCases := []struct {
		from string
		to   string
		want bool
	}{
		{pool.PoolStatusDraft, pool.PoolStatusActive, true},
		{pool.PoolStatusActive, pool.PoolStatusClosed, true},
		{pool.PoolStatusDraft, pool.PoolStatusClosed, false},
		{pool.PoolStatusClosed, pool.PoolStatusActive, false},
		{pool.PoolStatusActive, pool.PoolStatusDraft, false},
		{pool.PoolStatusActive, pool.PoolStatusActive, false},
	}
	for _, tc := range poolCases {
		if got := pool.CanTransitionPoolStatus(tc.from, tc.to); got != tc.want {
			t.Errorf("pool transition %s -> %s = %v, want %v", tc.from, tc.to, got, tc.want)
		}
	}

	quotaCases := []struct {
		from string
		to   string
		want bool
	}{
		{pool.QuotaStatePending, pool.QuotaStateActive, true},
		{pool.QuotaStateActive, pool.QuotaStateDelinquent, true},
		{pool.QuotaStateDelinquent, pool.QuotaStateActive, true},
		{pool.QuotaStateActive, pool.QuotaStateEligible, true},
		{pool.QuotaStateEligible, pool.QuotaStateScheduled, true},
		{pool.QuotaStateScheduled, pool.QuotaStateDelivered, true},
		{pool.QuotaStateScheduled, pool.QuotaStateRescheduled, true},
		{pool.QuotaStateRescheduled, pool.QuotaStateScheduled, true},
		{pool.QuotaStateDelivered, pool.QuotaStateEarlyExitSettled, true},
		{pool.QuotaStateActive, pool.QuotaStateTransferred, true},
		{pool.QuotaStatePending, pool.QuotaStateDelivered, false},
		{pool.QuotaStateEligible, pool.QuotaStateDelivered, false},
		{pool.QuotaStateDelivered, pool.QuotaStatePending, false},
		{pool.QuotaStateDelivered, pool.QuotaStateDelivered, false},
		{"UNKNOWN", pool.QuotaStateActive, false},
	}
	for _, tc := range quotaCases {
		if got := pool.CanTransitionQuotaState(tc.from, tc.to); got != tc.want {
			t.Errorf("quota transition %s -> %s = %v, want %v", tc.from, tc.to, got, tc.want)
		}
	}
}

func openPoolTestPool(t *testing.T) (*pgxpool.Pool, *pgxpool.Pool) {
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

	dbName := fmt.Sprintf("tranche_pool_test_%d", time.Now().UnixNano())
	quotedDB := pgx.Identifier{dbName}.Sanitize()
	if _, err := adminPool.Exec(ctx, "CREATE DATABASE "+quotedDB); err != nil {
		t.Fatalf("create test database: %v", err)
	}
	t.Cleanup(func() {
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if _, err := adminPool.Exec(cleanupCtx, `
			SELECT pg_terminate_backend(pid)
			FROM pg_stat_activity
			WHERE datname = $1 AND pid <> pg_backend_pid()`, dbName); err != nil {
			t.Errorf("terminate test database connections: %v", err)
			return
		}
		if _, err := adminPool.Exec(cleanupCtx, "DROP DATABASE IF EXISTS "+quotedDB); err != nil {
			t.Errorf("drop test database: %v", err)
		}
	})

	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatalf("parse test database URL: %v", err)
	}
	cfg.ConnConfig.Database = dbName
	db, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatalf("create test pool: %v", err)
	}
	t.Cleanup(db.Close)
	if err := db.Ping(ctx); err != nil {
		t.Fatalf("ping test database: %v", err)
	}
	if _, err := database.Migrate(ctx, db); err != nil {
		t.Fatalf("run migrations: %v", err)
	}
	return db, adminPool
}

func assertPoolCount(t *testing.T, ctx context.Context, db *pgxpool.Pool, label string, want int, query string, args ...any) {
	t.Helper()
	var got int
	if err := db.QueryRow(ctx, query, args...).Scan(&got); err != nil {
		t.Fatalf("query %s count: %v", label, err)
	}
	if got != want {
		t.Errorf("%s count = %d, want %d", label, got, want)
	}
}
