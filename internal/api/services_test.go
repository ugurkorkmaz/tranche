package api_test

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/ugurkorkmaz/tranche/internal/api"
	"github.com/ugurkorkmaz/tranche/internal/collateral"
	collateralv1 "github.com/ugurkorkmaz/tranche/internal/contracts/collateral/v1"
	commonv1 "github.com/ugurkorkmaz/tranche/internal/contracts/common/v1"
	liquidityv1 "github.com/ugurkorkmaz/tranche/internal/contracts/liquidity/v1"
	"github.com/ugurkorkmaz/tranche/internal/database"
	"github.com/ugurkorkmaz/tranche/internal/liquidity"
)

func TestLiquidityAndCollateralHandlers(t *testing.T) {
	db, _ := openAPITestPool(t)
	server, conn := startCoreAPIServer(t, db, api.Config{})
	ctx := context.Background()
	const (
		poolID       = "aaaaaaaa-0000-0000-0000-000000000001"
		quotaID      = "bbbbbbbb-0000-0000-0000-000000000002"
		allocationID = "cccccccc-0000-0000-0000-000000000003"
		participant  = "dddddddd-0000-0000-0000-000000000004"
	)

	if _, err := db.Exec(ctx, `
		INSERT INTO pool.pools (
			id, code, name, currency, amount_scale, delivery_strategy, status, policy_version
		)
		VALUES ($1::uuid, 'API-LIQ', 'API liquidity pool', 'TRY', 2, 'SEQUENTIAL', 'ACTIVE', 'v1')`,
		poolID); err != nil {
		t.Fatalf("seed api liquidity pool: %v", err)
	}
	if _, err := db.Exec(ctx, `
		INSERT INTO ledger.pool_ledgers (pool_id, currency, amount_scale, open_period)
		VALUES ($1::uuid, 'TRY', 2, 1)`, poolID); err != nil {
		t.Fatalf("seed api liquidity pool ledger: %v", err)
	}
	liquidityClient := liquidityv1.NewLiquidityServiceClient(conn)
	reserve, err := liquidityClient.ConfigureReserve(ctx, &liquidityv1.ConfigureReserveRequest{
		PoolId:         poolID,
		IdempotencyKey: "api-reserve-1",
		TargetAmount:   &commonv1.Money{Currency: "TRY", Scale: 2, Amount: 50000},
		PolicyVersion:  "v1",
	})
	if err != nil {
		t.Fatalf("configure reserve: %v", err)
	}
	if reserve.Reserve == nil || reserve.Reserve.TargetAmount.Amount != 50000 ||
		reserve.Reserve.AvailableAmount.Amount != 0 || reserve.Reserve.PolicyVersion != "v1" {
		t.Fatalf("reserve = %+v", reserve.Reserve)
	}
	_, err = liquidityClient.ConfigureReserve(ctx, &liquidityv1.ConfigureReserveRequest{
		PoolId:         poolID,
		IdempotencyKey: "api-reserve-1",
		TargetAmount:   &commonv1.Money{Currency: "TRY", Scale: 2, Amount: 60000},
		PolicyVersion:  "v1",
	})
	requireGRPCDetail(t, err, codes.AlreadyExists, "IDEMPOTENCY_CONFLICT")

	position, err := liquidityClient.GetLiquidityPosition(ctx, &liquidityv1.GetLiquidityPositionRequest{PoolId: poolID})
	if err != nil {
		t.Fatalf("get liquidity position: %v", err)
	}
	if position.Reserve == nil || position.Reserve.Id != reserve.Reserve.Id || len(position.BridgeTranches) != 0 {
		t.Fatalf("initial position = %+v", position)
	}

	facility, err := liquidityClient.CreateBridgeFacility(ctx, &liquidityv1.CreateBridgeFacilityRequest{
		IdempotencyKey: "api-facility-1",
		Code:           "API-BR-1",
		ProviderName:   "API Bank",
		CapAmount:      &commonv1.Money{Currency: "TRY", Scale: 2, Amount: 100000},
		FeeBps:         150,
		PolicyVersion:  "v1",
	})
	if err != nil {
		t.Fatalf("create bridge facility: %v", err)
	}
	if facility.Facility == nil || facility.Facility.Status != liquidityv1.BridgeFacilityStatus_BRIDGE_FACILITY_STATUS_ACTIVE ||
		facility.Facility.CapAmount.Amount != 100000 {
		t.Fatalf("facility = %+v", facility.Facility)
	}
	tranche, err := liquidityClient.OpenBridgeTranche(ctx, &liquidityv1.OpenBridgeTrancheRequest{
		IdempotencyKey:  "api-tranche-1",
		FacilityId:      facility.Facility.Id,
		PoolId:          poolID,
		PrincipalAmount: &commonv1.Money{Currency: "TRY", Scale: 2, Amount: 40000},
		DueOn:           "2030-12-31",
		PolicyVersion:   "v1",
	})
	if err != nil {
		t.Fatalf("open bridge tranche: %v", err)
	}
	if tranche.Tranche.State != liquidityv1.BridgeTrancheState_BRIDGE_TRANCHE_STATE_AVAILABLE ||
		tranche.Tranche.PrincipalAmount.Amount != 40000 ||
		tranche.Tranche.ReasonCode != commonv1.ReasonCode_REASON_CODE_FUNDED_BY_HYBRID_BRIDGE {
		t.Fatalf("tranche = %+v", tranche.Tranche)
	}
	_, err = liquidityClient.RepayBridgeTranche(ctx, &liquidityv1.RepayBridgeTrancheRequest{
		TrancheId:      tranche.Tranche.Id,
		IdempotencyKey: "api-repay-available",
		Amount:         &commonv1.Money{Currency: "TRY", Scale: 2, Amount: 1000},
		PolicyVersion:  "v1",
	})
	requireGRPCDetail(t, err, codes.FailedPrecondition, "FAILED_PRECONDITION")

	if err := database.WithTx(ctx, db, func(tx *database.Tx) error {
		_, err := liquidity.DrawBridgeTranche(ctx, tx, liquidity.DrawBridgeTrancheInput{
			IdempotencyKey: "api-internal-draw",
			TrancheID:      tranche.Tranche.Id,
		})
		return err
	}); err != nil {
		t.Fatalf("draw bridge tranche internally: %v", err)
	}
	repaid, err := liquidityClient.RepayBridgeTranche(ctx, &liquidityv1.RepayBridgeTrancheRequest{
		TrancheId:      tranche.Tranche.Id,
		IdempotencyKey: "api-repay-1",
		Amount:         &commonv1.Money{Currency: "TRY", Scale: 2, Amount: 15000},
		PolicyVersion:  "v2",
	})
	if err != nil {
		t.Fatalf("repay bridge tranche: %v", err)
	}
	if repaid.Tranche.State != liquidityv1.BridgeTrancheState_BRIDGE_TRANCHE_STATE_PARTIALLY_REPAID ||
		repaid.Tranche.OutstandingAmount.Amount != 25000 ||
		repaid.Tranche.PolicyVersion != "v2" ||
		repaid.Tranche.ReasonCode != commonv1.ReasonCode_REASON_CODE_BRIDGE_REPAYMENT {
		t.Fatalf("repaid tranche = %+v", repaid.Tranche)
	}

	slip, err := liquidityClient.RecordSlip(ctx, &liquidityv1.RecordSlipRequest{
		AllocationId:   allocationID,
		IdempotencyKey: "api-slip-1",
		PoolId:         poolID,
		QuotaId:        quotaID,
		FromPeriod:     3,
		ToPeriod:       5,
		SlippedAmount:  &commonv1.Money{Currency: "TRY", Scale: 2, Amount: 7500},
		PolicyVersion:  "v1",
	})
	if err != nil {
		t.Fatalf("record slip: %v", err)
	}
	if slip.SlipEvent == nil || slip.SlipEvent.FromPeriod != 3 || slip.SlipEvent.ToPeriod != 5 ||
		slip.SlipEvent.SlippedAmount.Amount != 7500 ||
		slip.SlipEvent.ReasonCode != commonv1.ReasonCode_REASON_CODE_SLIPPED_RESCHEDULED {
		t.Fatalf("slip event = %+v", slip.SlipEvent)
	}
	position, err = liquidityClient.GetLiquidityPosition(ctx, &liquidityv1.GetLiquidityPositionRequest{PoolId: poolID})
	if err != nil || len(position.BridgeTranches) != 1 ||
		position.BridgeTranches[0].State != liquidityv1.BridgeTrancheState_BRIDGE_TRANCHE_STATE_PARTIALLY_REPAID {
		t.Fatalf("position after tranche = %+v err=%v", position, err)
	}

	collateralClient := collateralv1.NewCollateralServiceClient(conn)
	created, err := collateralClient.CreateCollateral(ctx, &collateralv1.CreateCollateralRequest{
		IdempotencyKey: "api-collateral-1",
		QuotaId:        quotaID,
		ParticipantId:  participant,
		CollateralType: "PROPERTY",
		Description:    "API pledge",
		AppraisedValue: &commonv1.Money{Currency: "TRY", Scale: 2, Amount: 15000},
		PolicyVersion:  "v1",
	})
	if err != nil {
		t.Fatalf("create collateral: %v", err)
	}
	collateralID := created.Collateral.Id
	if created.Collateral.State != collateralv1.CollateralState_COLLATERAL_STATE_PLEDGED ||
		created.Collateral.AppraisedValue.Amount != 15000 {
		t.Fatalf("created collateral = %+v", created.Collateral)
	}
	got, err := collateralClient.GetCollateral(ctx, &collateralv1.GetCollateralRequest{CollateralId: collateralID})
	if err != nil || got.Collateral.Id != collateralID || len(got.Valuations) != 0 {
		t.Fatalf("get collateral = %+v err=%v", got, err)
	}
	valuedAt := time.Date(2030, 2, 1, 12, 0, 0, 0, time.UTC)
	valuation, err := collateralClient.RecordValuation(ctx, &collateralv1.RecordValuationRequest{
		CollateralId:   collateralID,
		IdempotencyKey: "api-valuation-1",
		AppraisedValue: &commonv1.Money{Currency: "TRY", Scale: 2, Amount: 12000},
		Source:         "api-appraiser",
		ValuedAt:       timestamppb.New(valuedAt),
	})
	if err != nil {
		t.Fatalf("record valuation: %v", err)
	}
	if valuation.Valuation.AppraisedValue.Amount != 12000 ||
		valuation.Valuation.Source != "api-appraiser" ||
		!valuation.Valuation.ValuedAt.AsTime().Equal(valuedAt) {
		t.Fatalf("valuation = %+v", valuation.Valuation)
	}
	got, err = collateralClient.GetCollateral(ctx, &collateralv1.GetCollateralRequest{CollateralId: collateralID})
	if err != nil || got.Collateral.AppraisedValue.Amount != 12000 || len(got.Valuations) != 1 {
		t.Fatalf("collateral after valuation = %+v err=%v", got, err)
	}

	opened, err := collateralClient.OpenDefault(ctx, &collateralv1.OpenDefaultRequest{
		IdempotencyKey: "api-default-1",
		QuotaId:        quotaID,
		CollateralId:   collateralID,
		MissedAmount:   &commonv1.Money{Currency: "TRY", Scale: 2, Amount: 1000},
		PolicyVersion:  "v1",
		ReasonCode:     commonv1.ReasonCode_REASON_CODE_COLLATERAL_DEFAULT,
	})
	if err != nil {
		t.Fatalf("open default: %v", err)
	}
	if opened.DefaultRecord.State != collateralv1.DefaultState_DEFAULT_STATE_OPEN ||
		opened.DefaultRecord.ReasonCode != commonv1.ReasonCode_REASON_CODE_COLLATERAL_DEFAULT ||
		opened.DefaultRecord.CollateralId != collateralID {
		t.Fatalf("default = %+v", opened.DefaultRecord)
	}
	performedAt := time.Date(2030, 2, 2, 9, 0, 0, 0, time.UTC)
	action, err := collateralClient.RecordDefaultAction(ctx, &collateralv1.RecordDefaultActionRequest{
		DefaultId:      opened.DefaultRecord.Id,
		IdempotencyKey: "api-default-action-1",
		ActionType:     collateralv1.DefaultActionType_DEFAULT_ACTION_TYPE_NOTICE,
		Note:           "notice sent",
		ActorRef:       "api-ops",
		PolicyVersion:  "v1",
		PerformedAt:    timestamppb.New(performedAt),
	})
	if err != nil {
		t.Fatalf("record default action: %v", err)
	}
	if action.Action.Status != collateralv1.ActionStatus_ACTION_STATUS_DONE ||
		action.Action.ActionType != collateralv1.DefaultActionType_DEFAULT_ACTION_TYPE_NOTICE ||
		action.Action.ReasonCode != commonv1.ReasonCode_REASON_CODE_DEFAULT_ESCALATION ||
		!action.Action.PerformedAt.AsTime().Equal(performedAt) {
		t.Fatalf("default action = %+v", action.Action)
	}
	if _, err := collateralClient.RecordDefaultAction(ctx, &collateralv1.RecordDefaultActionRequest{
		DefaultId:      opened.DefaultRecord.Id,
		IdempotencyKey: "api-default-action-resolve",
		ActionType:     collateralv1.DefaultActionType_DEFAULT_ACTION_TYPE_RESOLUTION,
		ActorRef:       "api-ops",
		PolicyVersion:  "v1",
	}); err != nil {
		t.Fatalf("resolve default: %v", err)
	}
	if err := database.WithTx(ctx, db, func(tx *database.Tx) error {
		resolved, err := collateral.GetDefault(ctx, tx, opened.DefaultRecord.Id)
		if err != nil {
			return err
		}
		if resolved.State != collateral.DefaultStateResolved {
			t.Errorf("resolved default state = %s", resolved.State)
		}
		restored, err := collateral.GetCollateral(ctx, tx, collateralID)
		if err != nil {
			return err
		}
		if restored.Collateral.State != collateral.StatePledged {
			t.Errorf("restored collateral state = %s", restored.Collateral.State)
		}
		return nil
	}); err != nil {
		t.Fatalf("verify resolved default: %v", err)
	}

	baseURL := "http://" + server.HTTPAddr()
	resp, err := http.Get(baseURL + "/v1/pools/" + poolID + "/liquidity")
	if err != nil {
		t.Fatalf("http get liquidity: %v", err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"target_amount"`) ||
		!strings.Contains(string(body), `BRIDGE_TRANCHE_STATE_PARTIALLY_REPAID`) {
		t.Fatalf("http liquidity = %d %s", resp.StatusCode, body)
	}
	resp, err = http.Get(baseURL + "/v1/collaterals/" + collateralID)
	if err != nil {
		t.Fatalf("http get collateral: %v", err)
	}
	body, _ = io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"PROPERTY"`) ||
		!strings.Contains(string(body), `"api-appraiser"`) {
		t.Fatalf("http collateral = %d %s", resp.StatusCode, body)
	}
}
