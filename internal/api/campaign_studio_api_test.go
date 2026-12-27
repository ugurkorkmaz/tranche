package api_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/grpc/codes"

	"github.com/ugurkorkmaz/tranche/internal/api"
	commonv1 "github.com/ugurkorkmaz/tranche/internal/contracts/common/v1"
	poolv1 "github.com/ugurkorkmaz/tranche/internal/contracts/pool/v1"
	runtimev1 "github.com/ugurkorkmaz/tranche/internal/contracts/runtime/v1"
)

func openAPISimDatabase(t *testing.T, adminPool *pgxpool.Pool) string {
	t.Helper()
	dsn := os.Getenv("TRANCHE_TEST_DATABASE_URL")
	parsed, err := url.Parse(dsn)
	if err != nil {
		t.Fatalf("parse test database URL: %v", err)
	}
	dbName := fmt.Sprintf("tranche_api_sim_%d", time.Now().UnixNano())
	quoted := pgx.Identifier{dbName}.Sanitize()
	ctx := context.Background()
	if _, err := adminPool.Exec(ctx, "CREATE DATABASE "+quoted); err != nil {
		t.Fatalf("create simulation test database: %v", err)
	}
	t.Cleanup(func() {
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_, _ = adminPool.Exec(cleanupCtx, `
			SELECT pg_terminate_backend(pid)
			FROM pg_stat_activity
			WHERE datname = $1 AND pid <> pg_backend_pid()`, dbName)
		if _, err := adminPool.Exec(cleanupCtx, "DROP DATABASE IF EXISTS "+quoted); err != nil {
			t.Errorf("drop simulation test database: %v", err)
		}
	})
	parsed.Path = "/" + dbName
	return parsed.String()
}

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

func TestCampaignCatalogAndSimulationStudioAPI(t *testing.T) {
	db, adminPool := openAPITestPool(t)
	simURL := openAPISimDatabase(t, adminPool)
	server, conn := startCoreAPIServer(t, db, api.Config{
		DemoMode:       true,
		SimDatabaseURL: simURL,
	})
	ctx := context.Background()
	poolClient := poolv1.NewPoolServiceClient(conn)
	runtimeClient := runtimev1.NewRuntimeServiceClient(conn)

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

	// Simulation studio comparison through gRPC.
	studioReq := &runtimev1.RunCampaignStudioRequest{
		IdempotencyKey: "studio-run-1",
		CampaignIds:    []string{campaign.Id, secondCreated.Campaign.Id},
		Scenarios:      []string{"baseline"},
		Seed:           42,
		Periods:        3,
		Participants:   4,
	}
	studioResp, err := runtimeClient.RunCampaignStudio(ctx, studioReq)
	if err != nil {
		t.Fatalf("run campaign studio: %v", err)
	}
	if len(studioResp.Results) != 2 {
		t.Fatalf("studio results len = %d, want 2", len(studioResp.Results))
	}
	fingerprints := map[string]bool{}
	for i, result := range studioResp.Results {
		wantCode := "API-CAM-1"
		if i == 1 {
			wantCode = "API-CAM-2"
		}
		if !result.Passed || result.Error != "" || result.Fingerprint == "" ||
			result.Scenario != "baseline" || result.CampaignCode != wantCode {
			t.Errorf("studio result %d = %+v", i, result)
		}
		var report struct {
			Scenario      string `json:"scenario"`
			CampaignCode  string `json:"campaign_code"`
			Fingerprint   string `json:"fingerprint"`
			PeriodResults []struct {
				ConservationBalanced bool `json:"conservation_balanced"`
				LedgerBalanced       bool `json:"ledger_balanced"`
				IdempotencyVerified  bool `json:"idempotency_verified"`
			} `json:"period_results"`
		}
		if err := json.Unmarshal([]byte(result.ReportJson), &report); err != nil {
			t.Fatalf("decode studio report: %v (%s)", err, result.ReportJson)
		}
		if report.Scenario != "baseline" || report.CampaignCode != wantCode ||
			report.Fingerprint != result.Fingerprint || len(report.PeriodResults) != 3 {
			t.Errorf("studio report %d = %+v", i, report)
		}
		for _, period := range report.PeriodResults {
			if !period.ConservationBalanced || !period.LedgerBalanced || !period.IdempotencyVerified {
				t.Errorf("studio report %d invariant = %+v", i, period)
			}
		}
		fingerprints[result.Fingerprint] = true
	}
	if len(fingerprints) != 2 {
		t.Errorf("campaign fingerprints = %v, want two distinct reports", fingerprints)
	}

	// Studio idempotency replay must not create new sim runs; conflict rejects.
	simPool, err := pgxpool.New(ctx, simURL)
	if err != nil {
		t.Fatalf("connect sim db: %v", err)
	}
	defer simPool.Close()
	var simRuns int
	if err := simPool.QueryRow(ctx, `SELECT count(*) FROM runtime.sim_runs WHERE name LIKE 'studio-%'`).Scan(&simRuns); err != nil {
		t.Fatalf("count studio sim runs: %v", err)
	}
	if simRuns != 2 {
		t.Fatalf("sim runs after studio run = %d, want 2", simRuns)
	}
	studioReplay, err := runtimeClient.RunCampaignStudio(ctx, studioReq)
	if err != nil || len(studioReplay.Results) != 2 ||
		studioReplay.Results[0].Fingerprint != studioResp.Results[0].Fingerprint {
		t.Fatalf("studio replay = %+v err=%v", studioReplay, err)
	}
	if err := simPool.QueryRow(ctx, `SELECT count(*) FROM runtime.sim_runs WHERE name LIKE 'studio-%'`).Scan(&simRuns); err != nil {
		t.Fatalf("count studio sim runs after replay: %v", err)
	}
	if simRuns != 2 {
		t.Fatalf("sim runs after replay = %d, want 2", simRuns)
	}
	conflictStudio := &runtimev1.RunCampaignStudioRequest{
		IdempotencyKey: studioReq.IdempotencyKey,
		CampaignIds:    studioReq.CampaignIds,
		Scenarios:      studioReq.Scenarios,
		Seed:           43,
		Periods:        studioReq.Periods,
		Participants:   studioReq.Participants,
	}
	_, err = runtimeClient.RunCampaignStudio(ctx, conflictStudio)
	requireGRPCDetail(t, err, codes.AlreadyExists, "IDEMPOTENCY_CONFLICT")

	// Empty campaign list defaults to active campaigns; empty scenarios to baseline.
	defaultResp, err := runtimeClient.RunCampaignStudio(ctx, &runtimev1.RunCampaignStudioRequest{
		IdempotencyKey: "studio-run-defaults", Seed: 7, Periods: 2, Participants: 3,
	})
	if err != nil || len(defaultResp.Results) != 2 {
		t.Fatalf("studio defaults = %+v err=%v", defaultResp, err)
	}
	_, err = runtimeClient.RunCampaignStudio(ctx, &runtimev1.RunCampaignStudioRequest{
		IdempotencyKey: "studio-run-bad-scenario", CampaignIds: []string{campaign.Id},
		Scenarios: []string{"unknown"}, Seed: 1, Periods: 2, Participants: 3,
	})
	requireGRPCDetail(t, err, codes.InvalidArgument, "INVALID_ARGUMENT")
	_, err = runtimeClient.RunCampaignStudio(ctx, &runtimev1.RunCampaignStudioRequest{
		IdempotencyKey: "studio-run-bad-campaign",
		CampaignIds:    []string{"00000000-0000-0000-0000-000000000000"},
		Seed:           1, Periods: 2, Participants: 3,
	})
	requireGRPCDetail(t, err, codes.NotFound, "NOT_FOUND")

	// REST studio route.
	restBody, _ := json.Marshal(map[string]any{
		"idempotency_key": "studio-rest-1",
		"campaign_ids":    []string{campaign.Id},
		"scenarios":       []string{"delay_wave"},
		"seed":            "9",
		"periods":         2,
		"participants":    3,
	})
	httpResp, err := http.Post(
		"http://"+server.HTTPAddr()+"/v1/simulation-studio/runs",
		"application/json",
		bytes.NewReader(restBody),
	)
	if err != nil {
		t.Fatalf("REST studio: %v", err)
	}
	restStudioBody, _ := io.ReadAll(httpResp.Body)
	_ = httpResp.Body.Close()
	if httpResp.StatusCode != http.StatusOK {
		t.Fatalf("REST studio status = %d: %s", httpResp.StatusCode, restStudioBody)
	}
	if !strings.Contains(string(restStudioBody), `"passed":true`) {
		t.Errorf("REST studio body = %s", restStudioBody)
	}

	// The main database must not receive simulation run rows from the studio.
	var mainSimRuns int
	if err := db.QueryRow(ctx, `SELECT count(*) FROM runtime.sim_runs`).Scan(&mainSimRuns); err != nil {
		t.Fatalf("count main sim runs: %v", err)
	}
	if mainSimRuns != 0 {
		t.Errorf("main db sim runs = %d, want 0 (studio must use isolated simulation db)", mainSimRuns)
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

func TestSimulationStudioRequiresDemoModeAndSimDatabase(t *testing.T) {
	db, _ := openAPITestPool(t)
	ctx := context.Background()

	serverNoSim, connNoSim := startCoreAPIServer(t, db, api.Config{DemoMode: true})
	clientNoSim := runtimev1.NewRuntimeServiceClient(connNoSim)
	_, err := clientNoSim.RunCampaignStudio(ctx, &runtimev1.RunCampaignStudioRequest{
		IdempotencyKey: "studio-no-db", Seed: 1, Periods: 1, Participants: 1,
	})
	requireGRPCDetail(t, err, codes.FailedPrecondition, "SIMULATION_UNAVAILABLE")
	_ = serverNoSim

	serverNoDemo, connNoDemo := startCoreAPIServer(t, db, api.Config{DemoMode: false})
	clientNoDemo := runtimev1.NewRuntimeServiceClient(connNoDemo)
	_, err = clientNoDemo.RunCampaignStudio(ctx, &runtimev1.RunCampaignStudioRequest{
		IdempotencyKey: "studio-no-demo", Seed: 1, Periods: 1, Participants: 1,
	})
	requireGRPCDetail(t, err, codes.PermissionDenied, "DEMO_MODE_DISABLED")
	_ = serverNoDemo
}
