package api

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"

	runtimev1 "github.com/ugurkorkmaz/tranche/internal/contracts/runtime/v1"
	"github.com/ugurkorkmaz/tranche/internal/database"
	"github.com/ugurkorkmaz/tranche/internal/ledger"
	"github.com/ugurkorkmaz/tranche/internal/pool"
	runtimepkg "github.com/ugurkorkmaz/tranche/internal/runtime"
	"github.com/ugurkorkmaz/tranche/internal/simulator"
)

// RuntimeHandler implements the generated RuntimeService server.
type RuntimeHandler struct {
	runtimev1.UnimplementedRuntimeServiceServer
	simDB    *pgxpool.Pool
	demoMode bool
}

var _ runtimev1.RuntimeServiceServer = (*RuntimeHandler)(nil)

func (h *RuntimeHandler) GetVirtualClock(ctx context.Context, _ *runtimev1.GetVirtualClockRequest) (*runtimev1.GetVirtualClockResponse, error) {
	tx, err := txFromContext(ctx)
	if err != nil {
		return nil, err
	}
	clock, err := runtimepkg.GetVirtualClock(ctx, tx)
	if err != nil {
		return nil, err
	}
	return &runtimev1.GetVirtualClockResponse{Clock: toProtoVirtualClock(clock)}, nil
}

func (h *RuntimeHandler) AdvanceVirtualClock(ctx context.Context, req *runtimev1.AdvanceVirtualClockRequest) (*runtimev1.AdvanceVirtualClockResponse, error) {
	tx, err := txFromContext(ctx)
	if err != nil {
		return nil, err
	}
	if req.AdvanceBy == nil {
		return nil, fmt.Errorf("%w: advance_by is required", ErrInvalidInput)
	}
	clock, err := runtimepkg.AdvanceVirtualClock(ctx, tx, runtimepkg.AdvanceClockInput{
		IdempotencyKey: req.IdempotencyKey,
		AdvanceBy:      req.AdvanceBy.AsDuration(),
	})
	if err != nil {
		return nil, err
	}
	return &runtimev1.AdvanceVirtualClockResponse{Clock: toProtoVirtualClock(clock)}, nil
}

func (h *RuntimeHandler) CreateBranch(ctx context.Context, req *runtimev1.CreateBranchRequest) (*runtimev1.CreateBranchResponse, error) {
	tx, err := txFromContext(ctx)
	if err != nil {
		return nil, err
	}
	branch, err := runtimepkg.CreateBranch(ctx, tx, runtimepkg.CreateBranchInput{
		IdempotencyKey: req.IdempotencyKey,
		Code:           req.Code,
		Name:           req.Name,
	})
	if err != nil {
		return nil, err
	}
	return &runtimev1.CreateBranchResponse{Branch: toProtoBranch(branch)}, nil
}

func (h *RuntimeHandler) ListBranches(ctx context.Context, _ *runtimev1.ListBranchesRequest) (*runtimev1.ListBranchesResponse, error) {
	tx, err := txFromContext(ctx)
	if err != nil {
		return nil, err
	}
	branches, err := runtimepkg.ListBranches(ctx, tx)
	if err != nil {
		return nil, err
	}
	response := &runtimev1.ListBranchesResponse{
		Branches: make([]*runtimev1.Branch, 0, len(branches)),
	}
	for _, branch := range branches {
		response.Branches = append(response.Branches, toProtoBranch(branch))
	}
	return response, nil
}

func (h *RuntimeHandler) CreateSimRun(ctx context.Context, req *runtimev1.CreateSimRunRequest) (*runtimev1.CreateSimRunResponse, error) {
	tx, err := txFromContext(ctx)
	if err != nil {
		return nil, err
	}
	run, err := runtimepkg.CreateSimRun(ctx, tx, runtimepkg.CreateSimRunInput{
		IdempotencyKey: req.IdempotencyKey,
		Name:           req.Name,
		Seed:           req.Seed,
		Scenario:       req.Scenario,
	})
	if err != nil {
		return nil, err
	}
	return &runtimev1.CreateSimRunResponse{SimRun: toProtoSimRun(run)}, nil
}

func (h *RuntimeHandler) StartSimRun(ctx context.Context, req *runtimev1.StartSimRunRequest) (*runtimev1.StartSimRunResponse, error) {
	tx, err := txFromContext(ctx)
	if err != nil {
		return nil, err
	}
	run, err := runtimepkg.StartSimRun(ctx, tx, runtimepkg.StartSimRunInput{
		IdempotencyKey: req.IdempotencyKey,
		SimRunID:       req.SimRunId,
		ClockAt:        timeFromProto(req.ClockAt),
	})
	if err != nil {
		return nil, err
	}
	return &runtimev1.StartSimRunResponse{SimRun: toProtoSimRun(run)}, nil
}

func (h *RuntimeHandler) FinishSimRun(ctx context.Context, req *runtimev1.FinishSimRunRequest) (*runtimev1.FinishSimRunResponse, error) {
	tx, err := txFromContext(ctx)
	if err != nil {
		return nil, err
	}
	run, err := runtimepkg.FinishSimRun(ctx, tx, runtimepkg.FinishSimRunInput{
		IdempotencyKey:  req.IdempotencyKey,
		SimRunID:        req.SimRunId,
		Status:          simRunStatusFromProto(req.Status),
		InvariantReport: json.RawMessage(req.InvariantReport),
		ClockAt:         timeFromProto(req.ClockAt),
	})
	if err != nil {
		return nil, err
	}
	return &runtimev1.FinishSimRunResponse{SimRun: toProtoSimRun(run)}, nil
}

func (h *RuntimeHandler) GetSimRun(ctx context.Context, req *runtimev1.GetSimRunRequest) (*runtimev1.GetSimRunResponse, error) {
	tx, err := txFromContext(ctx)
	if err != nil {
		return nil, err
	}
	run, err := runtimepkg.GetSimRun(ctx, tx, req.SimRunId)
	if err != nil {
		return nil, err
	}
	return &runtimev1.GetSimRunResponse{SimRun: toProtoSimRun(run)}, nil
}

func (h *RuntimeHandler) GetOutboxEvent(ctx context.Context, req *runtimev1.GetOutboxEventRequest) (*runtimev1.GetOutboxEventResponse, error) {
	tx, err := txFromContext(ctx)
	if err != nil {
		return nil, err
	}
	event, err := runtimepkg.GetOutboxEvent(ctx, tx, req.EventId)
	if err != nil {
		return nil, err
	}
	return &runtimev1.GetOutboxEventResponse{Event: toProtoOutboxEvent(event)}, nil
}

func (h *RuntimeHandler) ReplayOutboxEvent(ctx context.Context, req *runtimev1.ReplayOutboxEventRequest) (*runtimev1.ReplayOutboxEventResponse, error) {
	tx, err := txFromContext(ctx)
	if err != nil {
		return nil, err
	}
	event, err := runtimepkg.ReplayOutboxEvent(ctx, tx, runtimepkg.ReplayOutboxInput{
		IdempotencyKey: req.IdempotencyKey,
		EventID:        req.EventId,
	})
	if err != nil {
		return nil, err
	}
	return &runtimev1.ReplayOutboxEventResponse{Event: toProtoOutboxEvent(event)}, nil
}

func (h *RuntimeHandler) ListAuditLogs(ctx context.Context, req *runtimev1.ListAuditLogsRequest) (*runtimev1.ListAuditLogsResponse, error) {
	tx, err := txFromContext(ctx)
	if err != nil {
		return nil, err
	}
	logs, err := runtimepkg.ListAuditLogs(ctx, tx, runtimepkg.ListAuditLogsInput{
		ActorRef:   req.ActorRef,
		Action:     req.Action,
		EntityType: req.EntityType,
		EntityID:   req.EntityId,
	})
	if err != nil {
		return nil, err
	}
	response := &runtimev1.ListAuditLogsResponse{
		AuditLogs: make([]*runtimev1.AuditLog, 0, len(logs)),
	}
	for _, item := range logs {
		response.AuditLogs = append(response.AuditLogs, toProtoAuditLog(item))
	}
	return response, nil
}

const campaignStudioIdempotencyScope = "runtime.campaign_studio"

type campaignStudioResultPayload struct {
	CampaignID   string `json:"campaign_id"`
	CampaignCode string `json:"campaign_code"`
	CampaignName string `json:"campaign_name"`
	Scenario     string `json:"scenario"`
	Passed       bool   `json:"passed"`
	Fingerprint  string `json:"fingerprint"`
	ReportJSON   string `json:"report_json"`
	Error        string `json:"error,omitempty"`
}

func campaignStudioResponse(items []campaignStudioResultPayload) *runtimev1.RunCampaignStudioResponse {
	response := &runtimev1.RunCampaignStudioResponse{
		Results: make([]*runtimev1.CampaignStudioResult, 0, len(items)),
	}
	for _, item := range items {
		response.Results = append(response.Results, &runtimev1.CampaignStudioResult{
			CampaignId:   item.CampaignID,
			CampaignCode: item.CampaignCode,
			CampaignName: item.CampaignName,
			Scenario:     item.Scenario,
			Passed:       item.Passed,
			Fingerprint:  item.Fingerprint,
			ReportJson:   item.ReportJSON,
			Error:        item.Error,
		})
	}
	return response
}

func (h *RuntimeHandler) RunCampaignStudio(ctx context.Context, req *runtimev1.RunCampaignStudioRequest) (*runtimev1.RunCampaignStudioResponse, error) {
	tx, err := txFromContext(ctx)
	if err != nil {
		return nil, err
	}
	if !h.demoMode {
		return nil, ErrDemoDisabled
	}
	if h.simDB == nil {
		return nil, fmt.Errorf(
			"%w: set TRANCHE_SIM_DATABASE_URL and enable demo mode to use the simulation studio",
			ErrSimulationUnavailable,
		)
	}
	idempotencyKey := strings.TrimSpace(req.IdempotencyKey)
	if idempotencyKey == "" {
		return nil, fmt.Errorf("%w: idempotency_key is required", ErrInvalidInput)
	}
	campaigns := make([]pool.Campaign, 0)
	if len(req.CampaignIds) == 0 {
		items, err := pool.ListCampaigns(ctx, tx, pool.ListCampaignsInput{
			Status: pool.CampaignStatusActive,
		})
		if err != nil {
			return nil, err
		}
		if len(items) == 0 {
			return nil, fmt.Errorf(
				"%w: at least one ACTIVE campaign or campaign_id is required", ErrInvalidInput,
			)
		}
		campaigns = append(campaigns, items...)
	} else {
		seen := make(map[string]bool, len(req.CampaignIds))
		for _, rawID := range req.CampaignIds {
			id := strings.TrimSpace(rawID)
			if id == "" {
				return nil, fmt.Errorf("%w: campaign_id must not be empty", ErrInvalidInput)
			}
			if seen[id] {
				continue
			}
			seen[id] = true
			item, err := pool.GetCampaign(ctx, tx, id)
			if err != nil {
				return nil, err
			}
			campaigns = append(campaigns, item)
		}
	}
	scenarios := make([]string, 0)
	seenScenarios := make(map[string]bool)
	requestedScenarios := req.Scenarios
	if len(requestedScenarios) == 0 {
		requestedScenarios = []string{simulator.ScenarioBaseline}
	}
	validScenarios := make(map[string]bool, len(simulator.ScenarioNames))
	for _, name := range simulator.ScenarioNames {
		validScenarios[name] = true
	}
	for _, rawScenario := range requestedScenarios {
		scenario := strings.TrimSpace(rawScenario)
		if scenario == "" || !validScenarios[scenario] {
			return nil, fmt.Errorf("%w: unknown scenario %q", ErrInvalidInput, rawScenario)
		}
		if seenScenarios[scenario] {
			continue
		}
		seenScenarios[scenario] = true
		scenarios = append(scenarios, scenario)
	}
	if len(scenarios) == 0 {
		return nil, fmt.Errorf("%w: at least one scenario is required", ErrInvalidInput)
	}
	periods := req.Periods
	if periods == 0 {
		periods = 6
	}
	if periods < 1 || periods > 120 {
		return nil, fmt.Errorf("%w: periods must be between 1 and 120", ErrInvalidInput)
	}
	participants := req.Participants
	if participants == 0 {
		participants = 6
	}
	if participants < 1 || participants > 24 {
		return nil, fmt.Errorf("%w: participants must be between 1 and 24", ErrInvalidInput)
	}

	ledgerTx, err := tx.Scoped(database.Ledger)
	if err != nil {
		return nil, err
	}
	campaignIDs := make([]string, 0, len(campaigns))
	for _, campaign := range campaigns {
		campaignIDs = append(campaignIDs, campaign.ID)
	}
	hashInput := struct {
		CampaignIDs  []string `json:"campaign_ids"`
		Scenarios    []string `json:"scenarios"`
		Seed         int64    `json:"seed"`
		Periods      int32    `json:"periods"`
		Participants int32    `json:"participants"`
	}{
		CampaignIDs:  campaignIDs,
		Scenarios:    scenarios,
		Seed:         req.Seed,
		Periods:      periods,
		Participants: participants,
	}
	hashRaw, err := json.Marshal(hashInput)
	if err != nil {
		return nil, fmt.Errorf("api: hash campaign studio request: %w", err)
	}
	hash := sha256.Sum256(hashRaw)
	claim, err := ledger.ClaimIdempotency(
		ctx, ledgerTx, campaignStudioIdempotencyScope, idempotencyKey, hash[:],
	)
	if err != nil {
		return nil, err
	}
	if claim.Replay != nil {
		var stored []campaignStudioResultPayload
		if err := json.Unmarshal(claim.Replay.Body, &stored); err != nil {
			return nil, fmt.Errorf("api: decode stored campaign studio response: %w", err)
		}
		return campaignStudioResponse(stored), nil
	}

	results := make([]campaignStudioResultPayload, 0, len(campaigns)*len(scenarios))
	for _, campaign := range campaigns {
		spec := simulator.CampaignSpec{
			ID:                campaign.ID,
			Code:              campaign.Code,
			Name:              campaign.Name,
			ProductType:       campaign.ProductType,
			Currency:          campaign.Currency,
			Scale:             campaign.Scale,
			TermMonths:        campaign.TermMonths,
			InstallmentAmount: campaign.InstallmentAmount,
			TargetAmount:      campaign.TargetAmount,
			TargetPeriod:      campaign.TargetPeriod,
			DeliveryStrategy:  campaign.DeliveryStrategy,
			SplitCount:        campaign.SplitCount,
			EarlyExitAllowed:  campaign.EarlyExitAllowed,
			TransferAllowed:   campaign.TransferAllowed,
			RevisionAllowed:   campaign.RevisionAllowed,
			ReserveTarget:     campaign.ReserveTarget,
			BridgeCap:         campaign.BridgeCap,
			BridgeFeeBps:      campaign.BridgeFeeBps,
			PolicyVersion:     campaign.PolicyVersion,
		}
		for _, scenario := range scenarios {
			options := simulator.DefaultOptions(scenario, req.Seed)
			options.Periods = periods
			options.Participants = int(participants)
			options.Campaign = &spec
			options.Name = fmt.Sprintf("studio-%s-%s-%d", campaign.Code, scenario, req.Seed)
			report, runErr := simulator.Run(ctx, h.simDB, options)
			reportBytes, marshalErr := json.Marshal(report)
			if marshalErr != nil {
				return nil, fmt.Errorf("api: encode campaign studio report: %w", marshalErr)
			}
			item := campaignStudioResultPayload{
				CampaignID:   campaign.ID,
				CampaignCode: campaign.Code,
				CampaignName: campaign.Name,
				Scenario:     scenario,
				Fingerprint:  report.Fingerprint,
				ReportJSON:   string(reportBytes),
			}
			if runErr != nil {
				item.Error = runErr.Error()
			} else {
				item.Passed = true
			}
			results = append(results, item)
		}
	}
	body, err := json.Marshal(results)
	if err != nil {
		return nil, fmt.Errorf("api: encode campaign studio response: %w", err)
	}
	if err := ledger.CompleteIdempotency(
		ctx, ledgerTx, campaignStudioIdempotencyScope, idempotencyKey, 200, body,
	); err != nil {
		return nil, err
	}
	return campaignStudioResponse(results), nil
}
