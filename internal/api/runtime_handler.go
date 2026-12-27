package api

import (
	"context"
	"fmt"

	runtimev1 "github.com/ugurkorkmaz/tranche/internal/contracts/runtime/v1"
	runtimepkg "github.com/ugurkorkmaz/tranche/internal/runtime"
)

// RuntimeHandler implements the generated RuntimeService server.
type RuntimeHandler struct {
	runtimev1.UnimplementedRuntimeServiceServer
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
