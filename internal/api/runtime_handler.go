package api

import (
	"context"
	"fmt"

	runtimev1 "github.com/ugurkorkmaz/tranche/gen/go/tranche/runtime/v1"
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
