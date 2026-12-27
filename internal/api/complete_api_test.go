package api_test

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/ugurkorkmaz/tranche/internal/api"
	collateralv1 "github.com/ugurkorkmaz/tranche/internal/contracts/collateral/v1"
	commonv1 "github.com/ugurkorkmaz/tranche/internal/contracts/common/v1"
	ledgerv1 "github.com/ugurkorkmaz/tranche/internal/contracts/ledger/v1"
	liquidityv1 "github.com/ugurkorkmaz/tranche/internal/contracts/liquidity/v1"
	poolv1 "github.com/ugurkorkmaz/tranche/internal/contracts/pool/v1"
	runtimev1 "github.com/ugurkorkmaz/tranche/internal/contracts/runtime/v1"
	"github.com/ugurkorkmaz/tranche/internal/database"
	"github.com/ugurkorkmaz/tranche/internal/policy"
	runtimepkg "github.com/ugurkorkmaz/tranche/internal/runtime"
)

func TestCompleteAPISurface(t *testing.T) {
	db, _ := openAPITestPool(t)
	_, conn := startCoreAPIServer(t, db, api.Config{DemoMode: true})
	ctx := context.Background()

	poolClient := poolv1.NewPoolServiceClient(conn)
	created, err := poolClient.CreatePool(ctx, &poolv1.CreatePoolRequest{
		IdempotencyKey:   "full-pool-1",
		Code:             "FULL-POOL-1",
		Name:             "Full API Pool",
		Currency:         &commonv1.CurrencySpec{Currency: "TRY", Scale: 2},
		DeliveryStrategy: poolv1.DeliveryStrategy_DELIVERY_STRATEGY_LOTTERY,
		PolicyVersion:    "v1",
		StartsOn:         "2030-01-31",
		EndsOn:           "2031-01-31",
	})
	if err != nil {
		t.Fatalf("create pool: %v", err)
	}
	poolID := created.Pool.Id
	activated, err := poolClient.ActivatePool(ctx, &poolv1.ActivatePoolRequest{
		PoolId: poolID, IdempotencyKey: "full-pool-activate",
	})
	if err != nil || activated.Pool.Status != poolv1.PoolStatus_POOL_STATUS_ACTIVE {
		t.Fatalf("activate pool = %+v err=%v", activated, err)
	}
	liquidityClient := liquidityv1.NewLiquidityServiceClient(conn)
	for period := int32(1); period < 4; period++ {
		if _, err := liquidityClient.ClosePeriod(ctx, &liquidityv1.ClosePeriodRequest{
			PoolId: poolID, IdempotencyKey: fmt.Sprintf("full-prep-close-%d", period),
			Period: period, Currency: &commonv1.CurrencySpec{Currency: "TRY", Scale: 2},
			PolicyVersion: "prep", SlipDeltaPeriods: 1,
		}); err != nil {
			t.Fatalf("prepare close period %d: %v", period, err)
		}
	}
	bindTestPoolPolicy(t, ctx, conn, poolID,
		policy.OperationAllocation, policy.OperationRevision, policy.OperationTransfer)
	quotaIDs := make([]string, 0, 2)
	for _, quotaNo := range []string{"FQ-1", "FQ-2"} {
		quota, err := poolClient.CreateQuota(ctx, &poolv1.CreateQuotaRequest{
			PoolId: poolID, IdempotencyKey: "full-quota-" + quotaNo, QuotaNo: quotaNo,
			ParticipantId:     "11111111-1111-1111-1111-111111111111",
			TargetAmount:      &commonv1.Money{Currency: "TRY", Scale: 2, Amount: 12000},
			InstallmentAmount: &commonv1.Money{Currency: "TRY", Scale: 2, Amount: 1000},
			InstallmentCount:  12, TargetPeriod: 3,
			DeliveryStrategy: poolv1.DeliveryStrategy_DELIVERY_STRATEGY_SEQUENTIAL,
			PolicyVersion:    "v1",
		})
		if err != nil {
			t.Fatalf("create quota %s: %v", quotaNo, err)
		}
		quotaIDs = append(quotaIDs, quota.Quota.Id)
		stateResp, err := poolClient.TransitionQuotaState(ctx, &poolv1.TransitionQuotaStateRequest{
			QuotaId: quota.Quota.Id, IdempotencyKey: "full-quota-active-" + quotaNo,
			TargetState: poolv1.QuotaState_QUOTA_STATE_ACTIVE,
		})
		if err != nil || stateResp.Quota.State != poolv1.QuotaState_QUOTA_STATE_ACTIVE {
			t.Fatalf("activate quota %s: %+v err=%v", quotaNo, stateResp, err)
		}
	}
	schedules, err := poolClient.ListSchedules(ctx, &poolv1.ListSchedulesRequest{QuotaId: quotaIDs[0]})
	if err != nil || len(schedules.Schedules) != 12 {
		t.Fatalf("list schedules len=%d err=%v", len(schedules.Schedules), err)
	}
	draw, err := poolClient.RunDraw(ctx, &poolv1.RunDrawRequest{
		PoolId: poolID, IdempotencyKey: "full-draw-1", Period: 3, DrawNo: 1,
		Seed: []byte("0123456789abcdef"), Algorithm: "sha256-fisher-yates-v1", PolicyVersion: "v1",
	})
	if err != nil {
		t.Fatalf("run draw: %v", err)
	}
	gotDraw, err := poolClient.GetDraw(ctx, &poolv1.GetDrawRequest{DrawId: draw.Draw.Id})
	if err != nil || gotDraw.Draw.Id != draw.Draw.Id {
		t.Fatalf("get draw = %+v err=%v", gotDraw, err)
	}

	var allocationIDs []string
	for _, quotaID := range quotaIDs {
		alloc, err := poolClient.CreateAllocation(ctx, &poolv1.CreateAllocationRequest{
			IdempotencyKey: "full-alloc-" + quotaID,
			Plan: &poolv1.AllocationPlan{
				QuotaId: quotaID, Period: 4,
				Amount:        &commonv1.Money{Currency: "TRY", Scale: 2, Amount: 1000},
				FundingMix:    &poolv1.FundingMix{Hold: &commonv1.Money{Currency: "TRY", Scale: 2, Amount: 1000}},
				PolicyVersion: "v1", ReasonCode: commonv1.ReasonCode_REASON_CODE_SEQUENTIAL_DELIVERY,
			},
		})
		if err != nil {
			t.Fatalf("create allocation: %v", err)
		}
		allocationIDs = append(allocationIDs, alloc.Allocation.Id)
	}
	gotAlloc, err := poolClient.GetAllocation(ctx, &poolv1.GetAllocationRequest{AllocationId: allocationIDs[0]})
	if err != nil || gotAlloc.Allocation.Id != allocationIDs[0] {
		t.Fatalf("get allocation = %+v err=%v", gotAlloc, err)
	}
	if _, err := poolClient.ReviseQuota(ctx, &poolv1.ReviseQuotaRequest{
		QuotaId: quotaIDs[0], IdempotencyKey: "full-revise-1", EffectivePeriod: 4,
		NewTargetAmount:      &commonv1.Money{Currency: "TRY", Scale: 2, Amount: 14250},
		NewInstallmentAmount: &commonv1.Money{Currency: "TRY", Scale: 2, Amount: 1250},
		NewTermMonths:        12, PolicyVersion: "v1",
	}); err != nil {
		t.Fatalf("revise quota: %v", err)
	}
	if _, err := db.Exec(ctx, `UPDATE pool.quotas SET paid_amount = 5000 WHERE id = $1::uuid`, quotaIDs[0]); err != nil {
		t.Fatalf("set paid amount: %v", err)
	}
	exit, err := poolClient.RequestExit(ctx, &poolv1.RequestExitRequest{
		QuotaId: quotaIDs[0], IdempotencyKey: "full-exit-1",
		SettlementMode:     poolv1.SettlementMode_SETTLEMENT_MODE_INSTALLMENTS,
		InstallmentTrigger: poolv1.InstallmentTrigger_INSTALLMENT_TRIGGER_FIXED_DATE,
		MaxMonths:          1,
		PrincipalBase:      &commonv1.Money{Currency: "TRY", Scale: 2, Amount: 5000},
		WithheldAmount:     &commonv1.Money{Currency: "TRY", Scale: 2, Amount: 0},
		SettlementAmount:   &commonv1.Money{Currency: "TRY", Scale: 2, Amount: 5000},
		PolicyVersion:      "v1",
	})
	if err != nil {
		t.Fatalf("request exit: %v", err)
	}
	gotExit, err := poolClient.GetExit(ctx, &poolv1.GetExitRequest{ExitId: exit.Exit.Id})
	if err != nil || gotExit.Exit.Id != exit.Exit.Id {
		t.Fatalf("get exit = %+v err=%v", gotExit, err)
	}
	transfer, err := poolClient.TransferQuota(ctx, &poolv1.TransferQuotaRequest{
		QuotaId: quotaIDs[1], IdempotencyKey: "full-transfer-1",
		ToParticipantId: "22222222-2222-2222-2222-222222222222",
		TransferFee:     &commonv1.Money{Currency: "TRY", Scale: 2, Amount: 0},
		FeePayer:        poolv1.TransferFeePayer_TRANSFER_FEE_PAYER_NONE, PolicyVersion: "v1",
	})
	if err != nil {
		t.Fatalf("transfer quota: %v", err)
	}
	gotTransfer, err := poolClient.GetTransfer(ctx, &poolv1.GetTransferRequest{TransferId: transfer.Transfer.Id})
	if err != nil || gotTransfer.Transfer.Id != transfer.Transfer.Id {
		t.Fatalf("get transfer = %+v err=%v", gotTransfer, err)
	}

	if _, err := liquidityClient.ConfigureReserve(ctx, &liquidityv1.ConfigureReserveRequest{
		PoolId: poolID, IdempotencyKey: "full-reserve-1",
		TargetAmount:  &commonv1.Money{Currency: "TRY", Scale: 2, Amount: 50000},
		PolicyVersion: "v1",
	}); err != nil {
		t.Fatalf("configure reserve: %v", err)
	}
	facility, err := liquidityClient.CreateBridgeFacility(ctx, &liquidityv1.CreateBridgeFacilityRequest{
		IdempotencyKey: "full-facility-1", Code: "FULL-BR-1", ProviderName: "Full Bank",
		CapAmount: &commonv1.Money{Currency: "TRY", Scale: 2, Amount: 40000}, FeeBps: 150, PolicyVersion: "v1",
	})
	if err != nil {
		t.Fatalf("create facility: %v", err)
	}
	tranche, err := liquidityClient.OpenBridgeTranche(ctx, &liquidityv1.OpenBridgeTrancheRequest{
		IdempotencyKey: "full-tranche-1", FacilityId: facility.Facility.Id, PoolId: poolID,
		PrincipalAmount: &commonv1.Money{Currency: "TRY", Scale: 2, Amount: 40000}, DueOn: "2030-12-31", PolicyVersion: "v1",
	})
	if err != nil {
		t.Fatalf("open tranche: %v", err)
	}
	drawn, err := liquidityClient.DrawBridgeTranche(ctx, &liquidityv1.DrawBridgeTrancheRequest{
		TrancheId: tranche.Tranche.Id, IdempotencyKey: "full-draw-tranche-1",
	})
	if err != nil || drawn.Tranche.State != liquidityv1.BridgeTrancheState_BRIDGE_TRANCHE_STATE_DRAWN {
		t.Fatalf("draw tranche = %+v err=%v", drawn, err)
	}
	repaid, err := liquidityClient.RepayBridgeTranche(ctx, &liquidityv1.RepayBridgeTrancheRequest{
		TrancheId: tranche.Tranche.Id, IdempotencyKey: "full-repay-tranche-1",
		Amount: &commonv1.Money{Currency: "TRY", Scale: 2, Amount: 10000}, PolicyVersion: "v2",
	})
	if err != nil || repaid.Tranche.State != liquidityv1.BridgeTrancheState_BRIDGE_TRANCHE_STATE_PARTIALLY_REPAID {
		t.Fatalf("repay tranche = %+v err=%v", repaid, err)
	}
	closeResp, err := liquidityClient.ClosePeriod(ctx, &liquidityv1.ClosePeriodRequest{
		PoolId: poolID, IdempotencyKey: "full-close-period-1", Period: 4,
		Currency: &commonv1.CurrencySpec{Currency: "TRY", Scale: 2}, PolicyVersion: "close-v1",
		SlipDeltaPeriods: 1, MaxSlipCount: 1,
		MaxBridgeFeeBps: 1000, BridgeDueOn: "2030-12-31",
	})
	if err != nil {
		t.Fatalf("close period: %v", err)
	}
	if len(closeResp.SlippedAllocationIds) != 1 || len(closeResp.HeldAllocationIds) != 1 ||
		len(closeResp.SlipEventIds) != 1 || closeResp.BridgeFeesPaid != 600 ||
		closeResp.Conservation == nil || !closeResp.Conservation.Balanced ||
		closeResp.Conservation.Difference != 0 {
		t.Fatalf("close period = %+v conservation=%+v", closeResp, closeResp.Conservation)
	}

	collateralClient := collateralv1.NewCollateralServiceClient(conn)
	createdCollateral, err := collateralClient.CreateCollateral(ctx, &collateralv1.CreateCollateralRequest{
		IdempotencyKey: "full-collateral-1", QuotaId: quotaIDs[0],
		ParticipantId: "11111111-1111-1111-1111-111111111111", CollateralType: "PROPERTY",
		AppraisedValue: &commonv1.Money{Currency: "TRY", Scale: 2, Amount: 15000}, PolicyVersion: "v1",
	})
	if err != nil {
		t.Fatalf("create collateral: %v", err)
	}
	collateralID := createdCollateral.Collateral.Id
	lien, err := collateralClient.CreateLien(ctx, &collateralv1.CreateLienRequest{
		CollateralId: collateralID, IdempotencyKey: "full-lien-1", PoolId: poolID, Priority: 1,
		Amount: &commonv1.Money{Currency: "TRY", Scale: 2, Amount: 10000},
	})
	if err != nil {
		t.Fatalf("create lien: %v", err)
	}
	liens, err := collateralClient.ListLiens(ctx, &collateralv1.ListLiensRequest{CollateralId: collateralID})
	if err != nil || len(liens.Liens) != 1 || liens.Liens[0].Id != lien.Lien.Id {
		t.Fatalf("list liens = %+v err=%v", liens, err)
	}
	if _, err := collateralClient.ReleaseLien(ctx, &collateralv1.ReleaseLienRequest{
		LienId: lien.Lien.Id, IdempotencyKey: "full-release-lien-1",
	}); err != nil {
		t.Fatalf("release lien: %v", err)
	}
	released, err := collateralClient.ReleaseCollateral(ctx, &collateralv1.ReleaseCollateralRequest{
		CollateralId: collateralID, IdempotencyKey: "full-release-collateral-1",
	})
	if err != nil || released.Collateral.State != collateralv1.CollateralState_COLLATERAL_STATE_RELEASED {
		t.Fatalf("release collateral = %+v err=%v", released, err)
	}
	defaultCollateral, err := collateralClient.CreateCollateral(ctx, &collateralv1.CreateCollateralRequest{
		IdempotencyKey: "full-collateral-default", QuotaId: quotaIDs[1],
		ParticipantId: "11111111-1111-1111-1111-111111111111", CollateralType: "CASH",
		AppraisedValue: &commonv1.Money{Currency: "TRY", Scale: 2, Amount: 5000}, PolicyVersion: "v1",
	})
	if err != nil {
		t.Fatalf("create default collateral: %v", err)
	}
	openedDefault, err := collateralClient.OpenDefault(ctx, &collateralv1.OpenDefaultRequest{
		IdempotencyKey: "full-default-1", QuotaId: quotaIDs[1], CollateralId: defaultCollateral.Collateral.Id,
		MissedAmount: &commonv1.Money{Currency: "TRY", Scale: 2, Amount: 500}, PolicyVersion: "v1",
		ReasonCode: commonv1.ReasonCode_REASON_CODE_COLLATERAL_DEFAULT,
	})
	if err != nil {
		t.Fatalf("open default: %v", err)
	}
	if _, err := collateralClient.RecordDefaultAction(ctx, &collateralv1.RecordDefaultActionRequest{
		DefaultId: openedDefault.DefaultRecord.Id, IdempotencyKey: "full-default-notice",
		ActionType: collateralv1.DefaultActionType_DEFAULT_ACTION_TYPE_NOTICE,
		ActorRef:   "api-ops", PolicyVersion: "v1",
	}); err != nil {
		t.Fatalf("record default notice: %v", err)
	}
	gotDefault, err := collateralClient.GetDefault(ctx, &collateralv1.GetDefaultRequest{
		DefaultId: openedDefault.DefaultRecord.Id,
	})
	if err != nil || gotDefault.DefaultRecord.State != collateralv1.DefaultState_DEFAULT_STATE_NOTICE ||
		len(gotDefault.DefaultRecord.Actions) != 1 {
		t.Fatalf("get default = %+v err=%v", gotDefault, err)
	}

	runtimeClient := runtimev1.NewRuntimeServiceClient(conn)
	simRun, err := runtimeClient.CreateSimRun(ctx, &runtimev1.CreateSimRunRequest{
		IdempotencyKey: "full-sim-1", Name: "API Sim", Seed: 42, Scenario: "regular",
	})
	if err != nil {
		t.Fatalf("create sim run: %v", err)
	}
	if _, err := runtimeClient.StartSimRun(ctx, &runtimev1.StartSimRunRequest{
		SimRunId: simRun.SimRun.Id, IdempotencyKey: "full-sim-start",
	}); err != nil {
		t.Fatalf("start sim run: %v", err)
	}
	finished, err := runtimeClient.FinishSimRun(ctx, &runtimev1.FinishSimRunRequest{
		SimRunId: simRun.SimRun.Id, IdempotencyKey: "full-sim-finish",
		Status: runtimev1.SimRunStatus_SIM_RUN_STATUS_COMPLETED, InvariantReport: `{"ok":true}`,
	})
	if err != nil || finished.SimRun.Status != runtimev1.SimRunStatus_SIM_RUN_STATUS_COMPLETED {
		t.Fatalf("finish sim run = %+v err=%v", finished, err)
	}
	gotSim, err := runtimeClient.GetSimRun(ctx, &runtimev1.GetSimRunRequest{SimRunId: simRun.SimRun.Id})
	if err != nil || gotSim.SimRun.Id != simRun.SimRun.Id {
		t.Fatalf("get sim run = %+v err=%v", gotSim, err)
	}

	var outboxEvent runtimepkg.OutboxEvent
	if err := database.WithTx(ctx, db, func(tx *database.Tx) error {
		var err error
		outboxEvent, err = runtimepkg.WriteOutboxEventInCommand(ctx, tx, runtimepkg.OutboxEventInput{
			AggregateType: "pool", AggregateID: poolID, EventType: "PoolFullFlow",
			DedupeKey: "full-outbox-1", Payload: json.RawMessage(`{"ok":true}`),
		})
		return err
	}); err != nil {
		t.Fatalf("write outbox event: %v", err)
	}
	gotEvent, err := runtimeClient.GetOutboxEvent(ctx, &runtimev1.GetOutboxEventRequest{EventId: outboxEvent.EventID})
	if err != nil || gotEvent.Event.EventId != outboxEvent.EventID || gotEvent.Event.Status != runtimev1.OutboxStatus_OUTBOX_STATUS_PENDING {
		t.Fatalf("get outbox event = %+v err=%v", gotEvent, err)
	}
	replayed, err := runtimeClient.ReplayOutboxEvent(ctx, &runtimev1.ReplayOutboxEventRequest{
		EventId: outboxEvent.EventID, IdempotencyKey: "full-outbox-replay",
	})
	if err != nil || replayed.Event.Status != runtimev1.OutboxStatus_OUTBOX_STATUS_PENDING {
		t.Fatalf("replay outbox event = %+v err=%v", replayed, err)
	}

	if _, err := db.Exec(ctx, `
		INSERT INTO ledger.accounts (code, name, account_type, normal_balance, is_system)
		VALUES
			('api_asset', 'API asset', 'asset', 'debit', false),
			('api_liability', 'API liability', 'liability', 'credit', false)`); err != nil {
		t.Fatalf("insert api test accounts: %v", err)
	}
	ledgerClient := ledgerv1.NewLedgerServiceClient(conn)
	posted, err := ledgerClient.PostTransaction(ctx, &ledgerv1.PostTransactionRequest{
		IdempotencyKey: "full-ledger-post", Description: "reverse me",
		Currency: &commonv1.CurrencySpec{Currency: "TRY", Scale: 2}, PolicyVersion: "v1",
		ReasonCode: commonv1.ReasonCode_REASON_CODE_FUNDED_BY_RESERVE,
		Postings: []*ledgerv1.PostingInput{
			{AccountCode: "api_asset", Debit: 1000},
			{AccountCode: "api_liability", Credit: 1000},
		},
	})
	if err != nil {
		t.Fatalf("post ledger transaction: %v", err)
	}
	reversed, err := ledgerClient.ReverseTransaction(ctx, &ledgerv1.ReverseTransactionRequest{
		TransactionId: posted.Transaction.Id, IdempotencyKey: "full-ledger-reverse",
		Description: "api reversal", PolicyVersion: "v1",
		ReasonCode: commonv1.ReasonCode_REASON_CODE_POLICY_APPROVED,
	})
	if err != nil || reversed.Transaction.Id == posted.Transaction.Id || len(reversed.Transaction.Entries) != 2 {
		t.Fatalf("reverse transaction = %+v err=%v", reversed, err)
	}

	closed, err := poolClient.ClosePool(ctx, &poolv1.ClosePoolRequest{
		PoolId: poolID, IdempotencyKey: "full-pool-close",
	})
	if err != nil || closed.Pool.Status != poolv1.PoolStatus_POOL_STATUS_CLOSED {
		t.Fatalf("close pool = %+v err=%v", closed, err)
	}
	_ = time.Second
	_ = timestamppb.Now
}
