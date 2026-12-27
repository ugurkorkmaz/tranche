package api_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"testing"

	"google.golang.org/grpc/codes"

	"github.com/ugurkorkmaz/tranche/internal/api"
	commonv1 "github.com/ugurkorkmaz/tranche/internal/contracts/common/v1"
	poolv1 "github.com/ugurkorkmaz/tranche/internal/contracts/pool/v1"
)

func campaignCreateRequest(key, code string, strategy poolv1.DeliveryStrategy) *poolv1.CreateCampaignRequest {
	return &poolv1.CreateCampaignRequest{
		IdempotencyKey:    key,
		Code:              code,
		Name:              "Kampanya " + code,
		Description:       "API campaign test",
		ProductType:       "HOUSING",
		Currency:          &commonv1.CurrencySpec{Currency: "TRY", Scale: 2},
		TermMonths:        12,
		InstallmentAmount: &commonv1.Money{Currency: "TRY", Scale: 2, Amount: 100_000},
		TargetAmount:      &commonv1.Money{Currency: "TRY", Scale: 2, Amount: 1_200_000},
		TargetPeriod:      2,
		DeliveryStrategy:  strategy,
		SplitCount:        2,
		EarlyExitAllowed:  true,
		TransferAllowed:   true,
		RevisionAllowed:   true,
		ReserveTarget:     &commonv1.Money{Currency: "TRY", Scale: 2, Amount: 500_000},
		BridgeCap:         &commonv1.Money{Currency: "TRY", Scale: 2, Amount: 5_000_000},
		BridgeFeeBps:      150,
		PolicyVersion:     "v1",
	}
}

func TestCampaignCatalogAPI(t *testing.T) {
	db, _ := openAPITestPool(t)
	server, conn := startCoreAPIServer(t, db, api.Config{})
	ctx := context.Background()
	poolClient := poolv1.NewPoolServiceClient(conn)

	// Campaign CRUD through gRPC.
	createReq := campaignCreateRequest(
		"api-campaign-1", "API-CAM-1", poolv1.DeliveryStrategy_DELIVERY_STRATEGY_LOTTERY,
	)
	created, err := poolClient.CreateCampaign(ctx, createReq)
	if err != nil {
		t.Fatalf("create campaign: %v", err)
	}
	campaign := created.Campaign
	if campaign == nil || campaign.Id == "" || campaign.Code != "API-CAM-1" ||
		campaign.Status != poolv1.CampaignStatus_CAMPAIGN_STATUS_DRAFT ||
		campaign.Currency.Currency != "TRY" || campaign.Currency.Scale != 2 ||
		campaign.InstallmentAmount.Amount != 100_000 || campaign.TargetAmount.Amount != 1_200_000 ||
		campaign.ReserveTarget.Amount != 500_000 || campaign.BridgeCap.Amount != 5_000_000 ||
		campaign.DeliveryStrategy != poolv1.DeliveryStrategy_DELIVERY_STRATEGY_LOTTERY {
		t.Fatalf("created campaign = %+v", campaign)
	}
	replayed, err := poolClient.CreateCampaign(ctx, createReq)
	if err != nil || replayed.Campaign.Id != campaign.Id {
		t.Fatalf("replayed campaign = %+v err=%v", replayed, err)
	}
	conflictReq := campaignCreateRequest(
		"api-campaign-1", "API-CAM-1B", poolv1.DeliveryStrategy_DELIVERY_STRATEGY_LOTTERY,
	)
	_, err = poolClient.CreateCampaign(ctx, conflictReq)
	requireGRPCDetail(t, err, codes.AlreadyExists, "IDEMPOTENCY_CONFLICT")

	// Update DRAFT, activate, and verify REST list.
	updateReq := &poolv1.UpdateCampaignRequest{
		CampaignId:        campaign.Id,
		IdempotencyKey:    "api-campaign-update-1",
		Code:              campaign.Code,
		Name:              "Kampanya API-CAM-1 güncel",
		Description:       "Güncel açıklama",
		ProductType:       "HOUSING",
		Currency:          campaign.Currency,
		TermMonths:        12,
		InstallmentAmount: campaign.InstallmentAmount,
		TargetAmount:      campaign.TargetAmount,
		TargetPeriod:      2,
		DeliveryStrategy:  poolv1.DeliveryStrategy_DELIVERY_STRATEGY_SEQUENTIAL,
		SplitCount:        2,
		EarlyExitAllowed:  false,
		TransferAllowed:   true,
		RevisionAllowed:   false,
		ReserveTarget:     campaign.ReserveTarget,
		BridgeCap:         campaign.BridgeCap,
		BridgeFeeBps:      150,
		PolicyVersion:     "v1",
	}
	updated, err := poolClient.UpdateCampaign(ctx, updateReq)
	if err != nil || updated.Campaign.Name != "Kampanya API-CAM-1 güncel" ||
		updated.Campaign.DeliveryStrategy != poolv1.DeliveryStrategy_DELIVERY_STRATEGY_SEQUENTIAL ||
		updated.Campaign.EarlyExitAllowed {
		t.Fatalf("updated campaign = %+v err=%v", updated, err)
	}
	active, err := poolClient.ActivateCampaign(ctx, &poolv1.ActivateCampaignRequest{
		CampaignId: campaign.Id, IdempotencyKey: "api-campaign-activate-1",
	})
	if err != nil || active.Campaign.Status != poolv1.CampaignStatus_CAMPAIGN_STATUS_ACTIVE {
		t.Fatalf("activated campaign = %+v err=%v", active, err)
	}
	_, err = poolClient.UpdateCampaign(ctx, &poolv1.UpdateCampaignRequest{
		CampaignId:     campaign.Id,
		IdempotencyKey: "api-campaign-update-after-activate",
		Code:           campaign.Code, Name: "x", ProductType: "HOUSING",
		Currency: campaign.Currency, TermMonths: 12,
		InstallmentAmount: campaign.InstallmentAmount, TargetAmount: campaign.TargetAmount,
		TargetPeriod: 2, DeliveryStrategy: poolv1.DeliveryStrategy_DELIVERY_STRATEGY_SEQUENTIAL,
		SplitCount: 2, ReserveTarget: campaign.ReserveTarget, BridgeCap: campaign.BridgeCap,
		PolicyVersion: "v1",
	})
	requireGRPCDetail(t, err, codes.FailedPrecondition, "FAILED_PRECONDITION")

	secondReq := campaignCreateRequest(
		"api-campaign-2", "API-CAM-2", poolv1.DeliveryStrategy_DELIVERY_STRATEGY_SEQUENTIAL,
	)
	secondReq.ReserveTarget = &commonv1.Money{Currency: "TRY", Scale: 2, Amount: 0}
	secondReq.BridgeCap = &commonv1.Money{Currency: "TRY", Scale: 2, Amount: 0}
	secondReq.BridgeFeeBps = 0
	secondReq.EarlyExitAllowed = false
	secondCreated, err := poolClient.CreateCampaign(ctx, secondReq)
	if err != nil {
		t.Fatalf("create second campaign: %v", err)
	}
	if _, err := poolClient.ActivateCampaign(ctx, &poolv1.ActivateCampaignRequest{
		CampaignId: secondCreated.Campaign.Id, IdempotencyKey: "api-campaign-2-activate",
	}); err != nil {
		t.Fatalf("activate second campaign: %v", err)
	}

	list, err := poolClient.ListCampaigns(ctx, &poolv1.ListCampaignsRequest{
		Status: poolv1.CampaignStatus_CAMPAIGN_STATUS_ACTIVE,
	})
	if err != nil || len(list.Campaigns) != 2 {
		t.Fatalf("active campaigns = %+v err=%v", list, err)
	}
	got, err := poolClient.GetCampaign(ctx, &poolv1.GetCampaignRequest{CampaignId: campaign.Id})
	if err != nil || got.Campaign.Code != "API-CAM-1" {
		t.Fatalf("get campaign = %+v err=%v", got, err)
	}
	_, err = poolClient.GetCampaign(ctx, &poolv1.GetCampaignRequest{CampaignId: "00000000-0000-0000-0000-000000000000"})
	requireGRPCDetail(t, err, codes.NotFound, "NOT_FOUND")

	restResp, err := http.Get("http://" + server.HTTPAddr() + "/v1/campaigns?status=CAMPAIGN_STATUS_ACTIVE")
	if err != nil {
		t.Fatalf("REST list campaigns: %v", err)
	}
	body, _ := io.ReadAll(restResp.Body)
	_ = restResp.Body.Close()
	if restResp.StatusCode != http.StatusOK {
		t.Fatalf("REST campaigns status = %d: %s", restResp.StatusCode, body)
	}
	var restList struct {
		Campaigns []struct {
			ID     string `json:"id"`
			Status string `json:"status"`
		} `json:"campaigns"`
	}
	if err := json.Unmarshal(body, &restList); err != nil || len(restList.Campaigns) != 2 {
		t.Fatalf("REST campaigns = %s err=%v", body, err)
	}
	if restList.Campaigns[0].Status != "CAMPAIGN_STATUS_ACTIVE" {
		t.Errorf("REST campaign = %+v", restList.Campaigns[0])
	}

	// Archive lifecycle through gRPC.
	archived, err := poolClient.ArchiveCampaign(ctx, &poolv1.ArchiveCampaignRequest{
		CampaignId: campaign.Id, IdempotencyKey: "api-campaign-archive-1",
	})
	if err != nil || archived.Campaign.Status != poolv1.CampaignStatus_CAMPAIGN_STATUS_ARCHIVED {
		t.Fatalf("archived campaign = %+v err=%v", archived, err)
	}
	_, err = poolClient.ActivateCampaign(ctx, &poolv1.ActivateCampaignRequest{
		CampaignId: campaign.Id, IdempotencyKey: "api-campaign-reactivate",
	})
	requireGRPCDetail(t, err, codes.FailedPrecondition, "FAILED_PRECONDITION")
}
