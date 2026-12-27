package collateral_test

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ugurkorkmaz/tranche/internal/collateral"
	"github.com/ugurkorkmaz/tranche/internal/database"
	"github.com/ugurkorkmaz/tranche/internal/policy"
	"github.com/ugurkorkmaz/tranche/internal/pool"
)

func TestGateDeliveryCollateral(t *testing.T) {
	db, _ := openCollateralTestPool(t)
	ctx := context.Background()
	parentPool := createGatePool(t, ctx, db, "GATE-DELIVERY")
	quota := createGateQuota(t, ctx, db, parentPool.ID, "GD-1", 3)
	gate := collateral.NewGate()

	verify := func() error {
		return database.WithTx(ctx, db, func(tx *database.Tx) error {
			return gate.VerifyDeliveryCollateral(ctx, tx, pool.DeliveryCollateralCheckInput{
				Pool: parentPool, Quota: quota, Period: 3, Amount: quota.TargetAmount,
			})
		})
	}
	if err := verify(); !errors.Is(err, collateral.ErrCollateralRequired) {
		t.Fatalf("delivery without collateral error = %v, want ErrCollateralRequired", err)
	}

	collateralID, _ := createGateCollateral(t, ctx, db, quota.ID, parentPool.ID, 15000, 10000, "gate-delivery-1")
	if err := verify(); !errors.Is(err, collateral.ErrCollateralRequired) {
		t.Fatalf("delivery with partial lien error = %v, want ErrCollateralRequired", err)
	}
	err := database.WithTx(ctx, db, func(tx *database.Tx) error {
		_, err := collateral.CreateLien(ctx, tx, collateral.CreateLienInput{
			IdempotencyKey: "gate-delivery-lien-2",
			CollateralID:   collateralID,
			PoolID:         parentPool.ID,
			Priority:       2,
			Amount:         2000,
		})
		return err
	})
	if err != nil {
		t.Fatalf("create second lien: %v", err)
	}
	if err := verify(); err != nil {
		t.Fatalf("delivery with full coverage error = %v, want nil", err)
	}

	var opened collateral.Default
	err = database.WithTx(ctx, db, func(tx *database.Tx) error {
		var err error
		opened, err = collateral.OpenDefault(ctx, tx, collateral.OpenDefaultInput{
			IdempotencyKey: "gate-delivery-default",
			QuotaID:        quota.ID,
			CollateralID:   collateralID,
			Currency:       "TRY",
			Scale:          2,
			MissedAmount:   1000,
			PolicyVersion:  "v1",
		})
		return err
	})
	if err != nil {
		t.Fatalf("open default for delivery gate test: %v", err)
	}
	if err := verify(); !errors.Is(err, collateral.ErrDefaultInProgress) {
		t.Fatalf("delivery with unresolved default error = %v, want ErrDefaultInProgress", err)
	}
	err = database.WithTx(ctx, db, func(tx *database.Tx) error {
		_, err := collateral.RecordDefaultAction(ctx, tx, collateral.RecordDefaultActionInput{
			IdempotencyKey: "gate-delivery-resolve",
			DefaultID:      opened.ID,
			ActionType:     collateral.ActionTypeResolution,
			ActorRef:       "ops-1",
			PolicyVersion:  "v1",
		})
		return err
	})
	if err != nil {
		t.Fatalf("resolve default: %v", err)
	}
	if err := verify(); err != nil {
		t.Fatalf("delivery after default resolution error = %v, want nil", err)
	}
}

func TestGateTransferCollateralAndOwnership(t *testing.T) {
	db, _ := openCollateralTestPool(t)
	ctx := context.Background()
	engine, err := policy.NewEngine(policy.DefaultLimits())
	if err != nil {
		t.Fatalf("create policy engine: %v", err)
	}
	parentPool := createGatePool(t, ctx, db, "GATE-TRANSFER")
	bindGateTestPolicy(t, ctx, db, engine, parentPool.ID, policy.OperationTransfer)
	delivered := createGateQuota(t, ctx, db, parentPool.ID, "GT-1", 3)
	deliverGateQuota(t, ctx, db, delivered)
	receiver := "55555555-5555-5555-5555-555555555555"
	gate := collateral.NewGate()

	transferInput := pool.TransferQuotaInput{
		IdempotencyKey:  "gate-transfer-1",
		QuotaID:         delivered.ID,
		ToParticipantID: receiver,
		TransferFee:     0,
		FeePayer:        pool.FeePayerNone,
		Actor:           gateTestActor,
	}
	tryTransfer := func(input pool.TransferQuotaInput) (pool.TransferQuotaResult, error) {
		var result pool.TransferQuotaResult
		err := database.WithTx(ctx, db, func(tx *database.Tx) error {
			var err error
			result, err = pool.TransferQuota(ctx, tx, engine, gate, input)
			return err
		})
		return result, err
	}

	if _, err := tryTransfer(transferInput); !errors.Is(err, collateral.ErrCollateralRequired) ||
		!errors.Is(err, pool.ErrCollateralNotVerified) {
		t.Fatalf("transfer without collateral error = %v, want ErrCollateralRequired and ErrCollateralNotVerified", err)
	}
	assertCollateralCount(t, ctx, db, "transfers after missing collateral", 0,
		`SELECT count(*) FROM pool.transfers WHERE quota_id = $1::uuid`, delivered.ID)
	assertCollateralCount(t, ctx, db, "transfer idempotency rows after missing collateral", 0,
		`SELECT count(*) FROM ledger.idempotency_keys WHERE scope = $1 AND idempotency_key = $2`,
		pool.ScopeTransferQuota, transferInput.IdempotencyKey)
	loadedQuota := mustGetDefaultTestQuota(t, ctx, db, delivered.ID)
	if loadedQuota.ParticipantID != delivered.ParticipantID {
		t.Fatalf("quota participant after blocked transfer = %s, want %s", loadedQuota.ParticipantID, delivered.ParticipantID)
	}

	collateralID, _ := createGateCollateral(t, ctx, db, delivered.ID, parentPool.ID, 15000, 10000, "gate-transfer-collateral")
	if _, err := tryTransfer(transferInput); !errors.Is(err, collateral.ErrCollateralRequired) {
		t.Fatalf("transfer with partial lien error = %v, want ErrCollateralRequired", err)
	}
	err = database.WithTx(ctx, db, func(tx *database.Tx) error {
		_, err := collateral.CreateLien(ctx, tx, collateral.CreateLienInput{
			IdempotencyKey: "gate-transfer-lien-2",
			CollateralID:   collateralID,
			PoolID:         parentPool.ID,
			Priority:       2,
			Amount:         2000,
		})
		return err
	})
	if err != nil {
		t.Fatalf("create transfer coverage lien: %v", err)
	}
	result, err := tryTransfer(transferInput)
	if err != nil {
		t.Fatalf("transfer with collateral coverage: %v", err)
	}
	if result.Transfer.State != pool.TransferStateCompleted ||
		result.Quota.ID != delivered.ID || result.Quota.ParticipantID != receiver {
		t.Errorf("transfer result = %+v", result)
	}
	loadedCollateral := mustGetDefaultTestCollateral(t, ctx, db, collateralID)
	if loadedCollateral.ParticipantID != receiver || loadedCollateral.State != collateral.StatePledged {
		t.Errorf("collateral after transfer = %+v, want PLEDGED with receiver participant", loadedCollateral)
	}
	assertCollateralCount(t, ctx, db, "transfers after collateral coverage", 1,
		`SELECT count(*) FROM pool.transfers WHERE quota_id = $1::uuid`, delivered.ID)

	active := createGateQuota(t, ctx, db, parentPool.ID, "GT-2", 3)
	activeResult, err := tryTransfer(pool.TransferQuotaInput{
		IdempotencyKey:  "gate-transfer-active",
		QuotaID:         active.ID,
		ToParticipantID: "66666666-6666-6666-6666-666666666666",
		TransferFee:     0,
		FeePayer:        pool.FeePayerNone,
		Actor:           gateTestActor,
	})
	if err != nil {
		t.Fatalf("active quota transfer without collateral: %v", err)
	}
	if activeResult.Transfer.State != pool.TransferStateCompleted {
		t.Errorf("active transfer result = %+v", activeResult)
	}
}

func TestGateExitCollateralBlocksUntilReleased(t *testing.T) {
	db, _ := openCollateralTestPool(t)
	ctx := context.Background()
	parentPool := createGatePool(t, ctx, db, "GATE-EXIT")
	delivered := createGateQuota(t, ctx, db, parentPool.ID, "GE-1", 3)
	deliverGateQuota(t, ctx, db, delivered)
	if _, err := db.Exec(ctx, `
		UPDATE pool.quotas SET paid_amount = 5000 WHERE id = $1::uuid`, delivered.ID); err != nil {
		t.Fatalf("set delivered quota paid amount: %v", err)
	}
	collateralID, lienID := createGateCollateral(t, ctx, db, delivered.ID, parentPool.ID, 5000, 3000, "gate-exit-collateral")
	gate := collateral.NewGate()

	exitInput := pool.RequestExitInput{
		IdempotencyKey:     "gate-exit-1",
		QuotaID:            delivered.ID,
		SettlementMode:     pool.SettlementModeInstallments,
		InstallmentTrigger: pool.InstallmentTriggerFixedDate,
		MaxMonths:          1,
		PrincipalBase:      5000,
		WithheldAmount:     0,
		SettlementAmount:   5000,
		PolicyVersion:      "v1",
		FirstDueOn:         "2030-02-01",
	}
	tryExit := func(input pool.RequestExitInput) (pool.Exit, error) {
		var exit pool.Exit
		err := database.WithTx(ctx, db, func(tx *database.Tx) error {
			var err error
			exit, err = pool.RequestExit(ctx, tx, gate, input)
			return err
		})
		return exit, err
	}
	if _, err := tryExit(exitInput); !errors.Is(err, collateral.ErrCollateralBlocked) ||
		!errors.Is(err, pool.ErrCollateralNotVerified) {
		t.Fatalf("exit with active lien error = %v, want ErrCollateralBlocked and ErrCollateralNotVerified", err)
	}
	assertCollateralCount(t, ctx, db, "exits after blocked request", 0,
		`SELECT count(*) FROM pool.exits WHERE quota_id = $1::uuid`, delivered.ID)
	assertCollateralCount(t, ctx, db, "exit idempotency rows after blocked request", 0,
		`SELECT count(*) FROM ledger.idempotency_keys WHERE scope = $1 AND idempotency_key = $2`,
		pool.ScopeRequestExit, exitInput.IdempotencyKey)

	if err := database.WithTx(ctx, db, func(tx *database.Tx) error {
		_, err := collateral.ReleaseLien(ctx, tx, collateral.ReleaseLienInput{
			IdempotencyKey: "gate-exit-release-lien",
			LienID:         lienID,
		})
		return err
	}); err != nil {
		t.Fatalf("release lien: %v", err)
	}
	if _, err := tryExit(exitInput); !errors.Is(err, collateral.ErrCollateralBlocked) {
		t.Fatalf("exit with unreleased collateral error = %v, want ErrCollateralBlocked", err)
	}
	if err := database.WithTx(ctx, db, func(tx *database.Tx) error {
		_, err := collateral.ReleaseCollateral(ctx, tx, collateral.ReleaseCollateralInput{
			IdempotencyKey: "gate-exit-release-collateral",
			CollateralID:   collateralID,
		})
		return err
	}); err != nil {
		t.Fatalf("release collateral: %v", err)
	}
	exit, err := tryExit(exitInput)
	if err != nil {
		t.Fatalf("exit after releasing collateral: %v", err)
	}
	if exit.ID == "" || exit.State != pool.ExitStateRequested || exit.QuotaID != delivered.ID {
		t.Errorf("exit after collateral release = %+v", exit)
	}
	assertCollateralCount(t, ctx, db, "exits after collateral release", 1,
		`SELECT count(*) FROM pool.exits WHERE quota_id = $1::uuid`, delivered.ID)

	active := createGateQuota(t, ctx, db, parentPool.ID, "GE-2", 3)
	if _, err := db.Exec(ctx, `
		UPDATE pool.quotas SET paid_amount = 1000 WHERE id = $1::uuid`, active.ID); err != nil {
		t.Fatalf("set active quota paid amount: %v", err)
	}
	var opened collateral.Default
	if err := database.WithTx(ctx, db, func(tx *database.Tx) error {
		var err error
		opened, err = collateral.OpenDefault(ctx, tx, collateral.OpenDefaultInput{
			IdempotencyKey: "gate-exit-default",
			QuotaID:        active.ID,
			Currency:       "TRY",
			Scale:          2,
			MissedAmount:   500,
			PolicyVersion:  "v1",
		})
		return err
	}); err != nil {
		t.Fatalf("open default without collateral: %v", err)
	}
	defaultExitInput := pool.RequestExitInput{
		IdempotencyKey:     "gate-exit-default-blocked",
		QuotaID:            active.ID,
		SettlementMode:     pool.SettlementModeInstallments,
		InstallmentTrigger: pool.InstallmentTriggerFixedDate,
		MaxMonths:          1,
		PrincipalBase:      1000,
		WithheldAmount:     0,
		SettlementAmount:   1000,
		PolicyVersion:      "v1",
		FirstDueOn:         "2030-02-01",
	}
	if _, err := tryExit(defaultExitInput); !errors.Is(err, collateral.ErrCollateralBlocked) {
		t.Fatalf("exit with unresolved default error = %v, want ErrCollateralBlocked", err)
	}
	if err := database.WithTx(ctx, db, func(tx *database.Tx) error {
		_, err := collateral.RecordDefaultAction(ctx, tx, collateral.RecordDefaultActionInput{
			IdempotencyKey: "gate-exit-default-resolve",
			DefaultID:      opened.ID,
			ActionType:     collateral.ActionTypeResolution,
			ActorRef:       "ops-1",
			PolicyVersion:  "v1",
		})
		return err
	}); err != nil {
		t.Fatalf("resolve default: %v", err)
	}
	if _, err := tryExit(defaultExitInput); err != nil {
		t.Fatalf("exit after resolving default: %v", err)
	}
}

func createGatePool(t *testing.T, ctx context.Context, db *pgxpool.Pool, code string) pool.Pool {
	t.Helper()
	var result pool.Pool
	err := database.WithTx(ctx, db, func(tx *database.Tx) error {
		created, err := pool.CreatePool(ctx, tx, pool.CreatePoolInput{
			IdempotencyKey:   "gate-pool-" + code,
			Code:             code,
			Name:             "Pool " + code,
			Currency:         "TRY",
			Scale:            2,
			DeliveryStrategy: pool.DeliveryStrategySequential,
			PolicyVersion:    "v1",
			StartsOn:         "2030-01-31",
			EndsOn:           "2035-01-31",
		})
		if err != nil {
			return err
		}
		result, err = pool.ActivatePool(ctx, tx, pool.PoolActionInput{
			IdempotencyKey: "gate-activate-" + code,
			PoolID:         created.ID,
		})
		return err
	})
	if err != nil {
		t.Fatalf("create gate pool %s: %v", code, err)
	}
	return result
}

func createGateQuota(t *testing.T, ctx context.Context, db *pgxpool.Pool, poolID, quotaNo string, targetPeriod int32) pool.Quota {
	t.Helper()
	var result pool.Quota
	err := database.WithTx(ctx, db, func(tx *database.Tx) error {
		created, err := pool.CreateQuota(ctx, tx, pool.CreateQuotaInput{
			IdempotencyKey:    "gate-quota-" + poolID + "-" + quotaNo,
			PoolID:            poolID,
			QuotaNo:           quotaNo,
			ParticipantID:     testParticipant,
			TargetAmount:      12000,
			InstallmentAmount: 1000,
			InstallmentCount:  12,
			TargetPeriod:      targetPeriod,
		})
		if err != nil {
			return err
		}
		result, err = pool.TransitionQuotaState(ctx, tx, pool.QuotaTransitionInput{
			IdempotencyKey: "gate-quota-active-" + created.ID,
			QuotaID:        created.ID,
			TargetState:    pool.QuotaStateActive,
		})
		return err
	})
	if err != nil {
		t.Fatalf("create gate quota %s: %v", quotaNo, err)
	}
	return result
}

func deliverGateQuota(t *testing.T, ctx context.Context, db *pgxpool.Pool, quota pool.Quota) pool.Quota {
	t.Helper()
	current := quota
	for _, state := range []string{
		pool.QuotaStateEligible,
		pool.QuotaStateScheduled,
		pool.QuotaStateDelivered,
	} {
		err := database.WithTx(ctx, db, func(tx *database.Tx) error {
			updated, err := pool.TransitionQuotaState(ctx, tx, pool.QuotaTransitionInput{
				IdempotencyKey: fmt.Sprintf("gate-deliver-%s-%s", quota.ID, state),
				QuotaID:        quota.ID,
				TargetState:    state,
			})
			if err != nil {
				return err
			}
			current = updated
			return nil
		})
		if err != nil {
			t.Fatalf("deliver gate quota %s: %v", quota.ID, err)
		}
	}
	return current
}

func createGateCollateral(t *testing.T, ctx context.Context, db *pgxpool.Pool, quotaID, poolID string, value, lienAmount int64, keySuffix string) (string, string) {
	t.Helper()
	var collateralID, lienID string
	err := database.WithTx(ctx, db, func(tx *database.Tx) error {
		created, err := collateral.CreateCollateral(ctx, tx, collateral.CreateCollateralInput{
			IdempotencyKey: "gate-collateral-" + keySuffix,
			QuotaID:        quotaID,
			ParticipantID:  testParticipant,
			CollateralType: "PROPERTY",
			Currency:       "TRY",
			Scale:          2,
			AppraisedValue: value,
			PolicyVersion:  "v1",
		})
		if err != nil {
			return err
		}
		collateralID = created.ID
		if lienAmount == 0 {
			return nil
		}
		lien, err := collateral.CreateLien(ctx, tx, collateral.CreateLienInput{
			IdempotencyKey: "gate-lien-" + keySuffix,
			CollateralID:   created.ID,
			PoolID:         poolID,
			Priority:       1,
			Amount:         lienAmount,
		})
		if err != nil {
			return err
		}
		lienID = lien.ID
		return nil
	})
	if err != nil {
		t.Fatalf("create gate collateral %s: %v", keySuffix, err)
	}
	return collateralID, lienID
}

func mustGetDefaultTestQuota(t *testing.T, ctx context.Context, db *pgxpool.Pool, quotaID string) pool.Quota {
	t.Helper()
	var result pool.Quota
	err := database.WithTx(ctx, db, func(tx *database.Tx) error {
		var err error
		result, err = pool.GetQuota(ctx, tx, quotaID)
		return err
	})
	if err != nil {
		t.Fatalf("get quota %s: %v", quotaID, err)
	}
	return result
}
