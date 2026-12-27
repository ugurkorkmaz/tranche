package api_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"testing"

	"google.golang.org/grpc/codes"

	"github.com/ugurkorkmaz/tranche/internal/api"
	collateralv1 "github.com/ugurkorkmaz/tranche/internal/contracts/collateral/v1"
	commonv1 "github.com/ugurkorkmaz/tranche/internal/contracts/common/v1"
	liquidityv1 "github.com/ugurkorkmaz/tranche/internal/contracts/liquidity/v1"
	poolv1 "github.com/ugurkorkmaz/tranche/internal/contracts/pool/v1"
	"github.com/ugurkorkmaz/tranche/internal/policy"
)

func TestListAPIs(t *testing.T) {
	db, _ := openAPITestPool(t)
	server, conn := startCoreAPIServer(t, db, api.Config{})
	ctx := context.Background()
	poolClient := poolv1.NewPoolServiceClient(conn)
	liquidityClient := liquidityv1.NewLiquidityServiceClient(conn)
	collateralClient := collateralv1.NewCollateralServiceClient(conn)

	draftPool, err := poolClient.CreatePool(ctx, &poolv1.CreatePoolRequest{
		IdempotencyKey:   "list-pool-1",
		Code:             "LIST-POOL-1",
		Name:             "Draft pool",
		Currency:         &commonv1.CurrencySpec{Currency: "TRY", Scale: 2},
		DeliveryStrategy: poolv1.DeliveryStrategy_DELIVERY_STRATEGY_SEQUENTIAL,
		PolicyVersion:    "v1",
		StartsOn:         "2030-01-31",
	})
	if err != nil {
		t.Fatalf("create draft pool: %v", err)
	}
	activePool, err := poolClient.CreatePool(ctx, &poolv1.CreatePoolRequest{
		IdempotencyKey:   "list-pool-2",
		Code:             "LIST-POOL-2",
		Name:             "Active pool",
		Currency:         &commonv1.CurrencySpec{Currency: "TRY", Scale: 2},
		DeliveryStrategy: poolv1.DeliveryStrategy_DELIVERY_STRATEGY_LOTTERY,
		PolicyVersion:    "v1",
		StartsOn:         "2030-01-31",
	})
	if err != nil {
		t.Fatalf("create active pool: %v", err)
	}
	if _, err := poolClient.ActivatePool(ctx, &poolv1.ActivatePoolRequest{
		PoolId: activePool.Pool.Id, IdempotencyKey: "list-pool-2-activate",
	}); err != nil {
		t.Fatalf("activate pool: %v", err)
	}
	bindTestPoolPolicy(t, ctx, conn, activePool.Pool.Id, policy.OperationAllocation)

	createQuota := func(key, no, participant string, activate bool) *poolv1.Quota {
		t.Helper()
		created, err := poolClient.CreateQuota(ctx, &poolv1.CreateQuotaRequest{
			PoolId: activePool.Pool.Id, IdempotencyKey: key, QuotaNo: no,
			ParticipantId:     participant,
			TargetAmount:      &commonv1.Money{Currency: "TRY", Scale: 2, Amount: 12000},
			InstallmentAmount: &commonv1.Money{Currency: "TRY", Scale: 2, Amount: 1000},
			InstallmentCount:  12, TargetPeriod: 2,
			DeliveryStrategy: poolv1.DeliveryStrategy_DELIVERY_STRATEGY_LOTTERY,
			PolicyVersion:    "v1",
		})
		if err != nil {
			t.Fatalf("create quota %s: %v", no, err)
		}
		if activate {
			activated, err := poolClient.TransitionQuotaState(ctx, &poolv1.TransitionQuotaStateRequest{
				QuotaId: created.Quota.Id, IdempotencyKey: key + "-active",
				TargetState: poolv1.QuotaState_QUOTA_STATE_ACTIVE,
			})
			if err != nil {
				t.Fatalf("activate quota %s: %v", no, err)
			}
			return activated.Quota
		}
		return created.Quota
	}
	activeQuota := createQuota("list-quota-1", "LIST-Q1", "11111111-1111-1111-1111-111111111111", true)
	pendingQuota := createQuota("list-quota-2", "LIST-Q2", "22222222-2222-2222-2222-222222222222", false)

	allocation, err := poolClient.CreateAllocation(ctx, &poolv1.CreateAllocationRequest{
		IdempotencyKey: "list-allocation-1",
		Plan: &poolv1.AllocationPlan{
			QuotaId: activeQuota.Id, Period: 2,
			Amount:        &commonv1.Money{Currency: "TRY", Scale: 2, Amount: 1000},
			FundingMix:    &poolv1.FundingMix{Hold: &commonv1.Money{Currency: "TRY", Scale: 2, Amount: 1000}},
			PolicyVersion: "v1", ReasonCode: commonv1.ReasonCode_REASON_CODE_SEQUENTIAL_DELIVERY,
		},
	})
	if err != nil {
		t.Fatalf("create allocation: %v", err)
	}
	facility, err := liquidityClient.CreateBridgeFacility(ctx, &liquidityv1.CreateBridgeFacilityRequest{
		IdempotencyKey: "list-facility-1", Code: "LIST-BR-1", ProviderName: "List Bank",
		CapAmount: &commonv1.Money{Currency: "TRY", Scale: 2, Amount: 50000}, FeeBps: 150, PolicyVersion: "v1",
	})
	if err != nil {
		t.Fatalf("create facility: %v", err)
	}
	collateral, err := collateralClient.CreateCollateral(ctx, &collateralv1.CreateCollateralRequest{
		IdempotencyKey: "list-collateral-1", QuotaId: activeQuota.Id,
		ParticipantId: "11111111-1111-1111-1111-111111111111", CollateralType: "PROPERTY",
		AppraisedValue: &commonv1.Money{Currency: "TRY", Scale: 2, Amount: 15000}, PolicyVersion: "v1",
	})
	if err != nil {
		t.Fatalf("create collateral: %v", err)
	}
	openedDefault, err := collateralClient.OpenDefault(ctx, &collateralv1.OpenDefaultRequest{
		IdempotencyKey: "list-default-1", QuotaId: activeQuota.Id, CollateralId: collateral.Collateral.Id,
		MissedAmount: &commonv1.Money{Currency: "TRY", Scale: 2, Amount: 500}, PolicyVersion: "v1",
		ReasonCode: commonv1.ReasonCode_REASON_CODE_COLLATERAL_DEFAULT,
	})
	if err != nil {
		t.Fatalf("open default: %v", err)
	}

	t.Run("list pools and filter by status", func(t *testing.T) {
		all, err := poolClient.ListPools(ctx, &poolv1.ListPoolsRequest{})
		if err != nil {
			t.Fatalf("list pools: %v", err)
		}
		if len(all.Pools) != 2 {
			t.Fatalf("pools len = %d, want 2", len(all.Pools))
		}
		if all.Pools[0].Id != activePool.Pool.Id || all.Pools[1].Id != draftPool.Pool.Id {
			// Creation timestamps can tie; verify both ids are present and search is filterable.
			found := map[string]bool{}
			for _, item := range all.Pools {
				found[item.Id] = true
			}
			if !found[activePool.Pool.Id] || !found[draftPool.Pool.Id] {
				t.Errorf("pool ids = %v", all.Pools)
			}
		}
		draft, err := poolClient.ListPools(ctx, &poolv1.ListPoolsRequest{Status: poolv1.PoolStatus_POOL_STATUS_DRAFT})
		if err != nil || len(draft.Pools) != 1 || draft.Pools[0].Id != draftPool.Pool.Id {
			t.Fatalf("draft pools = %+v err=%v", draft, err)
		}
		active, err := poolClient.ListPools(ctx, &poolv1.ListPoolsRequest{Status: poolv1.PoolStatus_POOL_STATUS_ACTIVE})
		if err != nil || len(active.Pools) != 1 || active.Pools[0].Id != activePool.Pool.Id {
			t.Fatalf("active pools = %+v err=%v", active, err)
		}
		_, err = poolClient.ListPools(ctx, &poolv1.ListPoolsRequest{Status: poolv1.PoolStatus(99)})
		requireGRPCDetail(t, err, codes.InvalidArgument, "INVALID_ARGUMENT")

		resp, err := http.Get("http://" + server.HTTPAddr() + "/v1/pools?status=POOL_STATUS_DRAFT")
		if err != nil {
			t.Fatalf("REST list pools: %v", err)
		}
		body, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("REST list pools status = %d: %s", resp.StatusCode, body)
		}
		var rest struct {
			Pools []struct {
				ID   string `json:"id"`
				Code string `json:"code"`
			} `json:"pools"`
		}
		if err := json.Unmarshal(body, &rest); err != nil {
			t.Fatalf("decode REST list pools: %v (%s)", err, body)
		}
		if len(rest.Pools) != 1 || rest.Pools[0].ID != draftPool.Pool.Id || rest.Pools[0].Code != "LIST-POOL-1" {
			t.Fatalf("REST draft pools = %+v", rest.Pools)
		}
	})

	t.Run("list quotas with filters", func(t *testing.T) {
		byPool, err := poolClient.ListQuotas(ctx, &poolv1.ListQuotasRequest{PoolId: activePool.Pool.Id})
		if err != nil || len(byPool.Quotas) != 2 {
			t.Fatalf("quotas by pool len=%d err=%v", len(byPool.Quotas), err)
		}
		for _, quota := range byPool.Quotas {
			if quota.PoolId != activePool.Pool.Id {
				t.Errorf("quota pool id = %s, want %s", quota.PoolId, activePool.Pool.Id)
			}
		}
		byState, err := poolClient.ListQuotas(ctx, &poolv1.ListQuotasRequest{
			PoolId: activePool.Pool.Id, State: poolv1.QuotaState_QUOTA_STATE_ACTIVE,
		})
		if err != nil || len(byState.Quotas) != 1 || byState.Quotas[0].Id != activeQuota.Id {
			t.Fatalf("active quotas = %+v err=%v", byState, err)
		}
		byParticipant, err := poolClient.ListQuotas(ctx, &poolv1.ListQuotasRequest{
			ParticipantId: pendingQuota.ParticipantId,
		})
		if err != nil || len(byParticipant.Quotas) != 1 || byParticipant.Quotas[0].Id != pendingQuota.Id {
			t.Fatalf("participant quotas = %+v err=%v", byParticipant, err)
		}
		empty, err := poolClient.ListQuotas(ctx, &poolv1.ListQuotasRequest{
			PoolId: "00000000-0000-0000-0000-000000000000",
		})
		if err != nil || len(empty.Quotas) != 0 {
			t.Fatalf("empty quotas = %+v err=%v", empty, err)
		}
		_, err = poolClient.ListQuotas(ctx, &poolv1.ListQuotasRequest{PoolId: "not-a-uuid"})
		requireGRPCDetail(t, err, codes.InvalidArgument, "INVALID_ARGUMENT")
		_, err = poolClient.ListQuotas(ctx, &poolv1.ListQuotasRequest{State: poolv1.QuotaState(99)})
		requireGRPCDetail(t, err, codes.InvalidArgument, "INVALID_ARGUMENT")
	})

	t.Run("list allocations with filters", func(t *testing.T) {
		byPool, err := poolClient.ListAllocations(ctx, &poolv1.ListAllocationsRequest{PoolId: activePool.Pool.Id})
		if err != nil || len(byPool.Allocations) != 1 || byPool.Allocations[0].Id != allocation.Allocation.Id {
			t.Fatalf("allocations by pool = %+v err=%v", byPool, err)
		}
		if byPool.Allocations[0].Plan.FundingMix.Hold.Amount != 1000 {
			t.Errorf("allocation plan = %+v", byPool.Allocations[0].Plan)
		}
		byQuota, err := poolClient.ListAllocations(ctx, &poolv1.ListAllocationsRequest{QuotaId: pendingQuota.Id})
		if err != nil || len(byQuota.Allocations) != 0 {
			t.Fatalf("allocations by quota = %+v err=%v", byQuota, err)
		}
		_, err = poolClient.ListAllocations(ctx, &poolv1.ListAllocationsRequest{QuotaId: "bad"})
		requireGRPCDetail(t, err, codes.InvalidArgument, "INVALID_ARGUMENT")
	})

	t.Run("list bridge facilities", func(t *testing.T) {
		response, err := liquidityClient.ListBridgeFacilities(ctx, &liquidityv1.ListBridgeFacilitiesRequest{})
		if err != nil || len(response.Facilities) != 1 ||
			response.Facilities[0].Id != facility.Facility.Id ||
			response.Facilities[0].Code != "LIST-BR-1" ||
			response.Facilities[0].CapAmount.Amount != 50000 {
			t.Fatalf("bridge facilities = %+v err=%v", response, err)
		}
	})

	t.Run("list collateral and defaults", func(t *testing.T) {
		collaterals, err := collateralClient.ListCollaterals(ctx, &collateralv1.ListCollateralsRequest{QuotaId: activeQuota.Id})
		if err != nil || len(collaterals.Collaterals) != 1 ||
			collaterals.Collaterals[0].Id != collateral.Collateral.Id ||
			collaterals.Collaterals[0].AppraisedValue.Amount != 15000 {
			t.Fatalf("collaterals = %+v err=%v", collaterals, err)
		}
		other, err := collateralClient.ListCollaterals(ctx, &collateralv1.ListCollateralsRequest{QuotaId: pendingQuota.Id})
		if err != nil || len(other.Collaterals) != 0 {
			t.Fatalf("other collaterals = %+v err=%v", other, err)
		}
		_, err = collateralClient.ListCollaterals(ctx, &collateralv1.ListCollateralsRequest{QuotaId: "bad"})
		requireGRPCDetail(t, err, codes.InvalidArgument, "INVALID_ARGUMENT")

		defaults, err := collateralClient.ListDefaults(ctx, &collateralv1.ListDefaultsRequest{})
		if err != nil || len(defaults.Defaults) != 1 ||
			defaults.Defaults[0].Id != openedDefault.DefaultRecord.Id ||
			len(defaults.Defaults[0].Actions) != 0 {
			t.Fatalf("defaults = %+v err=%v", defaults, err)
		}
		byQuota, err := collateralClient.ListDefaults(ctx, &collateralv1.ListDefaultsRequest{QuotaId: activeQuota.Id})
		if err != nil || len(byQuota.Defaults) != 1 {
			t.Fatalf("defaults by quota = %+v err=%v", byQuota, err)
		}
		_, err = collateralClient.ListDefaults(ctx, &collateralv1.ListDefaultsRequest{QuotaId: "bad"})
		requireGRPCDetail(t, err, codes.InvalidArgument, "INVALID_ARGUMENT")
	})
}
