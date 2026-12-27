package pool_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/ugurkorkmaz/tranche/internal/database"
	"github.com/ugurkorkmaz/tranche/internal/policy"
	"github.com/ugurkorkmaz/tranche/internal/pool"
)

func TestBoundPolicyContextUsesLedgerOpenPeriod(t *testing.T) {
	db, _ := openPoolTestPool(t)
	ctx := context.Background()
	engine, err := policy.NewEngine(policy.DefaultLimits())
	if err != nil {
		t.Fatalf("create policy engine: %v", err)
	}
	parentPool := createActivePool(t, ctx, db, "pool-open-period", pool.DeliveryStrategySequential)
	quota := createActiveQuota(t, ctx, db, parentPool.ID, "OP-1")
	if _, err := db.Exec(ctx, `
		UPDATE ledger.pool_ledgers SET open_period = 2 WHERE pool_id = $1::uuid`, parentPool.ID); err != nil {
		t.Fatalf("set open period: %v", err)
	}
	bindPoolTestPolicy(t, ctx, db, engine, parentPool.ID, "pool.open.alloc",
		`clock.period == 2 && mutation.operation == "ALLOCATION" && mutation.period == 2`,
		policy.OperationAllocation)
	bindPoolTestPolicy(t, ctx, db, engine, parentPool.ID, "pool.open.revision",
		`clock.period == 2 && mutation.operation == "REVISION"`, policy.OperationRevision)
	bindPoolTestPolicy(t, ctx, db, engine, parentPool.ID, "pool.open.transfer",
		`clock.period == 2 && mutation.operation == "TRANSFER"`, policy.OperationTransfer)

	t.Run("allocation sees open period 2", func(t *testing.T) {
		err := database.WithTx(ctx, db, func(tx *database.Tx) error {
			_, err := pool.CreateAllocation(ctx, tx, engine, pool.StubCollateralGate{}, pool.CreateAllocationInput{
				IdempotencyKey: "open-alloc-1",
				Plan: pool.AllocationPlan{
					QuotaID: quota.ID, Period: 2, Currency: quota.Currency, Scale: quota.Scale,
					Amount: 1000, FundingMix: pool.FundingMix{Hold: 1000},
				},
				Actor: testPoolActor,
			})
			return err
		})
		if err != nil {
			t.Fatalf("allocation with open period 2: %v", err)
		}
	})

	t.Run("revision sees open period 2", func(t *testing.T) {
		err := database.WithTx(ctx, db, func(tx *database.Tx) error {
			_, err := pool.ReviseQuota(ctx, tx, engine, pool.ReviseQuotaInput{
				IdempotencyKey:       "open-revise-1",
				QuotaID:              quota.ID,
				EffectivePeriod:      2,
				NewTargetAmount:      13100,
				NewInstallmentAmount: 1100,
				NewTermMonths:        12,
				Actor:                testPoolActor,
			})
			return err
		})
		if err != nil {
			t.Fatalf("revision with open period 2: %v", err)
		}
	})

	t.Run("transfer sees open period 2", func(t *testing.T) {
		err := database.WithTx(ctx, db, func(tx *database.Tx) error {
			_, err := pool.TransferQuota(ctx, tx, engine, pool.StubCollateralGate{}, pool.TransferQuotaInput{
				IdempotencyKey:  "open-transfer-1",
				QuotaID:         quota.ID,
				ToParticipantID: "22222222-2222-2222-2222-222222222222",
				TransferFee:     0,
				FeePayer:        pool.FeePayerNone,
				Actor:           testPoolActor,
			})
			return err
		})
		if err != nil {
			t.Fatalf("transfer with open period 2: %v", err)
		}
	})

	t.Run("late period mutations are rejected after open period advances", func(t *testing.T) {
		if _, err := db.Exec(ctx, `
			UPDATE ledger.pool_ledgers SET open_period = 3 WHERE pool_id = $1::uuid`, parentPool.ID); err != nil {
			t.Fatalf("advance open period: %v", err)
		}
		err := database.WithTx(ctx, db, func(tx *database.Tx) error {
			_, err := pool.CreateAllocation(ctx, tx, engine, pool.StubCollateralGate{}, pool.CreateAllocationInput{
				IdempotencyKey: "late-alloc-2",
				Plan: pool.AllocationPlan{
					QuotaID: quota.ID, Period: 2, Currency: quota.Currency, Scale: quota.Scale,
					Amount: 1000, FundingMix: pool.FundingMix{Hold: 1000},
				},
				Actor: testPoolActor,
			})
			return err
		})
		if !errors.Is(err, pool.ErrInvalidPlan) {
			t.Fatalf("late allocation error = %v, want ErrInvalidPlan", err)
		}
		err = database.WithTx(ctx, db, func(tx *database.Tx) error {
			_, err := pool.ReviseQuota(ctx, tx, engine, pool.ReviseQuotaInput{
				IdempotencyKey: "late-revise-2", QuotaID: quota.ID, EffectivePeriod: 2,
				NewTargetAmount: 14200, NewInstallmentAmount: 1100, NewTermMonths: 12,
				Actor: testPoolActor,
			})
			return err
		})
		if !errors.Is(err, pool.ErrInvalidRevision) {
			t.Fatalf("late revision error = %v, want ErrInvalidRevision", err)
		}
		if _, err := db.Exec(ctx, `
			UPDATE pool.pools SET status = 'CLOSED' WHERE id = $1::uuid`, parentPool.ID); err != nil {
			t.Fatalf("close pool status: %v", err)
		}
		err = database.WithTx(ctx, db, func(tx *database.Tx) error {
			_, err := pool.TransferQuota(ctx, tx, engine, pool.StubCollateralGate{}, pool.TransferQuotaInput{
				IdempotencyKey:  "closed-transfer-1",
				QuotaID:         quota.ID,
				ToParticipantID: "33333333-3333-3333-3333-333333333333",
				TransferFee:     0,
				FeePayer:        pool.FeePayerNone,
				Actor:           testPoolActor,
			})
			return err
		})
		if !errors.Is(err, pool.ErrPoolNotActive) {
			t.Fatalf("closed pool transfer error = %v, want ErrPoolNotActive", err)
		}
	})
}

func TestMutationsLockPoolBeforeQuota(t *testing.T) {
	db, _ := openPoolTestPool(t)
	ctx := context.Background()
	engine, err := policy.NewEngine(policy.DefaultLimits())
	if err != nil {
		t.Fatalf("create policy engine: %v", err)
	}

	cases := []struct {
		name   string
		mutate func(ctx context.Context, tx *database.Tx, quota pool.Quota) error
	}{
		{
			name: "allocation",
			mutate: func(ctx context.Context, tx *database.Tx, quota pool.Quota) error {
				_, err := pool.CreateAllocation(ctx, tx, engine, pool.StubCollateralGate{}, pool.CreateAllocationInput{
					IdempotencyKey: "lock-alloc",
					Plan: pool.AllocationPlan{
						QuotaID: quota.ID, Period: 2, Currency: quota.Currency, Scale: quota.Scale,
						Amount: 1000, FundingMix: pool.FundingMix{Hold: 1000},
					},
					Actor: testPoolActor,
				})
				return err
			},
		},
		{
			name: "revision",
			mutate: func(ctx context.Context, tx *database.Tx, quota pool.Quota) error {
				_, err := pool.ReviseQuota(ctx, tx, engine, pool.ReviseQuotaInput{
					IdempotencyKey: "lock-revise", QuotaID: quota.ID, EffectivePeriod: 2,
					NewTargetAmount: 13100, NewInstallmentAmount: 1100, NewTermMonths: 12,
					Actor: testPoolActor,
				})
				return err
			},
		},
		{
			name: "transfer",
			mutate: func(ctx context.Context, tx *database.Tx, quota pool.Quota) error {
				_, err := pool.TransferQuota(ctx, tx, engine, pool.StubCollateralGate{}, pool.TransferQuotaInput{
					IdempotencyKey:  "lock-transfer",
					QuotaID:         quota.ID,
					ToParticipantID: "22222222-2222-2222-2222-222222222222",
					TransferFee:     0,
					FeePayer:        pool.FeePayerNone,
					Actor:           testPoolActor,
				})
				return err
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			code := "pool-lock-" + tc.name
			parentPool := createActivePool(t, ctx, db, code, pool.DeliveryStrategySequential)
			quota := createActiveQuota(t, ctx, db, parentPool.ID, "LOCK-"+tc.name)
			bindPoolTestPolicy(t, ctx, db, engine, parentPool.ID, "pool.lock."+tc.name,
				`actor.subject != ""`, policy.OperationAllocation, policy.OperationRevision, policy.OperationTransfer)

			locked := make(chan struct{})
			release := make(chan struct{})
			lockDone := make(chan error, 1)
			go func() {
				lockDone <- database.WithTx(ctx, db, func(tx *database.Tx) error {
					if _, err := pool.LockPool(ctx, tx, parentPool.ID); err != nil {
						return err
					}
					close(locked)
					<-release
					return nil
				})
			}()
			<-locked

			blockCtx, cancel := context.WithCancel(ctx)
			mutationDone := make(chan error, 1)
			go func() {
				mutationDone <- database.WithTx(blockCtx, db, func(tx *database.Tx) error {
					return tc.mutate(blockCtx, tx, quota)
				})
			}()
			select {
			case err := <-mutationDone:
				cancel()
				close(release)
				<-lockDone
				t.Fatalf("%s completed while pool row was locked: %v", tc.name, err)
			case <-time.After(100 * time.Millisecond):
				cancel()
			}
			select {
			case <-mutationDone:
			case <-time.After(2 * time.Second):
				close(release)
				<-lockDone
				t.Fatal("mutation did not stop after context cancellation")
			}
			close(release)
			if err := <-lockDone; err != nil {
				t.Fatalf("release pool lock: %v", err)
			}
		})
	}
}
