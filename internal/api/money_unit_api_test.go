package api_test

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"google.golang.org/grpc/codes"

	"github.com/ugurkorkmaz/tranche/internal/api"
	collateralv1 "github.com/ugurkorkmaz/tranche/internal/contracts/collateral/v1"
	commonv1 "github.com/ugurkorkmaz/tranche/internal/contracts/common/v1"
	poolv1 "github.com/ugurkorkmaz/tranche/internal/contracts/pool/v1"
)

func money(currency string, scale int32, amount int64) *commonv1.Money {
	return &commonv1.Money{Currency: currency, Scale: scale, Amount: amount}
}

func TestMoneyUnitValidation(t *testing.T) {
	db, _ := openAPITestPool(t)
	server, conn := startCoreAPIServer(t, db, api.Config{})
	ctx := context.Background()
	poolClient := poolv1.NewPoolServiceClient(conn)
	collateralClient := collateralv1.NewCollateralServiceClient(conn)
	const participantID = "11111111-1111-1111-1111-111111111111"

	createdPool, err := poolClient.CreatePool(ctx, &poolv1.CreatePoolRequest{
		IdempotencyKey:   "unit-pool-1",
		Code:             "UNIT-POOL-1",
		Name:             "Unit Pool",
		Currency:         &commonv1.CurrencySpec{Currency: "TRY", Scale: 2},
		DeliveryStrategy: poolv1.DeliveryStrategy_DELIVERY_STRATEGY_SEQUENTIAL,
		PolicyVersion:    "v1",
		StartsOn:         "2030-01-31",
	})
	if err != nil {
		t.Fatalf("create pool: %v", err)
	}
	poolID := createdPool.Pool.Id
	if _, err := poolClient.ActivatePool(ctx, &poolv1.ActivatePoolRequest{
		PoolId: poolID, IdempotencyKey: "unit-pool-activate",
	}); err != nil {
		t.Fatalf("activate pool: %v", err)
	}
	createdQuota, err := poolClient.CreateQuota(ctx, &poolv1.CreateQuotaRequest{
		PoolId: poolID, IdempotencyKey: "unit-quota-1", QuotaNo: "UNIT-Q1",
		ParticipantId:     participantID,
		TargetAmount:      money("TRY", 2, 12000),
		InstallmentAmount: money("TRY", 2, 1000),
		InstallmentCount:  12, TargetPeriod: 3,
		DeliveryStrategy: poolv1.DeliveryStrategy_DELIVERY_STRATEGY_SEQUENTIAL,
		PolicyVersion:    "v1",
	})
	if err != nil {
		t.Fatalf("create quota: %v", err)
	}
	quotaID := createdQuota.Quota.Id
	if _, err := poolClient.TransitionQuotaState(ctx, &poolv1.TransitionQuotaStateRequest{
		QuotaId: quotaID, IdempotencyKey: "unit-quota-active",
		TargetState: poolv1.QuotaState_QUOTA_STATE_ACTIVE,
	}); err != nil {
		t.Fatalf("activate quota: %v", err)
	}
	createdCollateral, err := collateralClient.CreateCollateral(ctx, &collateralv1.CreateCollateralRequest{
		IdempotencyKey: "unit-collateral-1", QuotaId: quotaID, ParticipantId: participantID,
		CollateralType: "PROPERTY",
		AppraisedValue: money("TRY", 2, 15000), PolicyVersion: "v1",
	})
	if err != nil {
		t.Fatalf("create collateral: %v", err)
	}
	collateralID := createdCollateral.Collateral.Id

	t.Run("create quota rejects mismatched and missing units", func(t *testing.T) {
		base := func(key string) *poolv1.CreateQuotaRequest {
			return &poolv1.CreateQuotaRequest{
				PoolId: poolID, IdempotencyKey: key, QuotaNo: "UNIT-BAD-" + key,
				ParticipantId:     participantID,
				TargetAmount:      money("TRY", 2, 12000),
				InstallmentAmount: money("TRY", 2, 1000),
				InstallmentCount:  12, TargetPeriod: 3,
				DeliveryStrategy: poolv1.DeliveryStrategy_DELIVERY_STRATEGY_SEQUENTIAL,
				PolicyVersion:    "v1",
			}
		}
		req := base("quota-target-currency")
		req.TargetAmount = money("USD", 2, 12000)
		_, err := poolClient.CreateQuota(ctx, req)
		requireGRPCDetail(t, err, codes.InvalidArgument, "INVALID_ARGUMENT")

		req = base("quota-installment-scale")
		req.InstallmentAmount = money("TRY", 0, 1000)
		_, err = poolClient.CreateQuota(ctx, req)
		requireGRPCDetail(t, err, codes.InvalidArgument, "INVALID_ARGUMENT")

		req = base("quota-fee-currency")
		req.ParticipationFeeFixed = money("USD", 2, 100)
		_, err = poolClient.CreateQuota(ctx, req)
		requireGRPCDetail(t, err, codes.InvalidArgument, "INVALID_ARGUMENT")

		req = base("quota-target-missing-currency")
		req.TargetAmount = &commonv1.Money{Scale: 2, Amount: 12000}
		_, err = poolClient.CreateQuota(ctx, req)
		requireGRPCDetail(t, err, codes.InvalidArgument, "INVALID_ARGUMENT")
	})

	t.Run("create allocation rejects funding mix unit mismatch", func(t *testing.T) {
		_, err := poolClient.CreateAllocation(ctx, &poolv1.CreateAllocationRequest{
			IdempotencyKey: "unit-alloc-mismatch",
			Plan: &poolv1.AllocationPlan{
				QuotaId: quotaID, Period: 3,
				Amount: money("TRY", 2, 1000),
				FundingMix: &poolv1.FundingMix{
					Hold:    money("TRY", 2, 900),
					Reserve: money("TRY", 0, 100),
				},
				PolicyVersion: "v1",
				ReasonCode:    commonv1.ReasonCode_REASON_CODE_SEQUENTIAL_DELIVERY,
			},
		})
		requireGRPCDetail(t, err, codes.InvalidArgument, "INVALID_ARGUMENT")
	})

	t.Run("revise quota rejects non-quota unit", func(t *testing.T) {
		_, err := poolClient.ReviseQuota(ctx, &poolv1.ReviseQuotaRequest{
			QuotaId: quotaID, IdempotencyKey: "unit-revise-mismatch",
			EffectivePeriod: 3, NewTermMonths: 12, PolicyVersion: "v1",
			NewTargetAmount:      money("TRY", 2, 15000),
			NewInstallmentAmount: money("USD", 2, 1250),
		})
		requireGRPCDetail(t, err, codes.InvalidArgument, "INVALID_ARGUMENT")
	})

	t.Run("request exit rejects mismatched withheld unit", func(t *testing.T) {
		_, err := poolClient.RequestExit(ctx, &poolv1.RequestExitRequest{
			QuotaId: quotaID, IdempotencyKey: "unit-exit-mismatch",
			SettlementMode:   poolv1.SettlementMode_SETTLEMENT_MODE_LUMP_SUM,
			PrincipalBase:    money("TRY", 2, 5000),
			WithheldAmount:   money("USD", 2, 0),
			SettlementAmount: money("TRY", 2, 5000),
			PolicyVersion:    "v1",
		})
		requireGRPCDetail(t, err, codes.InvalidArgument, "INVALID_ARGUMENT")
	})

	t.Run("transfer quota rejects mismatched fee scale", func(t *testing.T) {
		_, err := poolClient.TransferQuota(ctx, &poolv1.TransferQuotaRequest{
			QuotaId: quotaID, IdempotencyKey: "unit-transfer-mismatch",
			ToParticipantId: "22222222-2222-2222-2222-222222222222",
			TransferFee:     money("TRY", 0, 0),
			FeePayer:        poolv1.TransferFeePayer_TRANSFER_FEE_PAYER_NONE,
			PolicyVersion:   "v1",
		})
		requireGRPCDetail(t, err, codes.InvalidArgument, "INVALID_ARGUMENT")
	})

	t.Run("create lien rejects mismatched amount unit", func(t *testing.T) {
		_, err := collateralClient.CreateLien(ctx, &collateralv1.CreateLienRequest{
			CollateralId: collateralID, IdempotencyKey: "unit-lien-mismatch",
			PoolId: poolID, Priority: 1,
			Amount: money("USD", 2, 1000),
		})
		requireGRPCDetail(t, err, codes.InvalidArgument, "INVALID_ARGUMENT")
	})

	t.Run("REST create quota shares unit validation", func(t *testing.T) {
		body := `{"idempotency_key":"unit-rest-quota","quota_no":"UNIT-REST-BAD",` +
			`"participant_id":"` + participantID + `",` +
			`"target_amount":{"currency":"USD","scale":2,"amount":12000},` +
			`"installment_amount":{"currency":"TRY","scale":2,"amount":1000},` +
			`"installment_count":12,"target_period":3,` +
			`"delivery_strategy":"DELIVERY_STRATEGY_SEQUENTIAL","policy_version":"v1"}`
		resp, err := http.Post(
			"http://"+server.HTTPAddr()+"/v1/pools/"+poolID+"/quotas",
			"application/json", strings.NewReader(body),
		)
		if err != nil {
			t.Fatalf("REST create quota: %v", err)
		}
		responseBody, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusBadRequest || !strings.Contains(string(responseBody), `"code":"INVALID_ARGUMENT"`) {
			t.Fatalf("REST mismatch response = %d %s", resp.StatusCode, responseBody)
		}
	})
}
