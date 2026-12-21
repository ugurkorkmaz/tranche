package api

import (
	"context"

	liquidityv1 "github.com/ugurkorkmaz/tranche/gen/go/tranche/liquidity/v1"
	"github.com/ugurkorkmaz/tranche/internal/liquidity"
)

// LiquidityHandler implements the generated LiquidityService server.
type LiquidityHandler struct {
	liquidityv1.UnimplementedLiquidityServiceServer
}

var _ liquidityv1.LiquidityServiceServer = (*LiquidityHandler)(nil)

func (h *LiquidityHandler) GetLiquidityPosition(ctx context.Context, req *liquidityv1.GetLiquidityPositionRequest) (*liquidityv1.GetLiquidityPositionResponse, error) {
	tx, err := txFromContext(ctx)
	if err != nil {
		return nil, err
	}
	position, err := liquidity.GetLiquidityPosition(ctx, tx, req.PoolId)
	if err != nil {
		return nil, err
	}
	response := &liquidityv1.GetLiquidityPositionResponse{
		BridgeTranches: make([]*liquidityv1.BridgeTranche, 0, len(position.BridgeTranches)),
	}
	if position.Reserve != nil {
		response.Reserve = toProtoReserve(*position.Reserve)
	}
	for _, tranche := range position.BridgeTranches {
		response.BridgeTranches = append(response.BridgeTranches, toProtoBridgeTranche(tranche))
	}
	return response, nil
}

func (h *LiquidityHandler) ConfigureReserve(ctx context.Context, req *liquidityv1.ConfigureReserveRequest) (*liquidityv1.ConfigureReserveResponse, error) {
	tx, err := txFromContext(ctx)
	if err != nil {
		return nil, err
	}
	target, currency, scale, err := requireMoney("target_amount", req.TargetAmount)
	if err != nil {
		return nil, err
	}
	reserve, err := liquidity.ConfigureReserve(ctx, tx, liquidity.ConfigureReserveInput{
		IdempotencyKey: req.IdempotencyKey,
		PoolID:         req.PoolId,
		Currency:       currency,
		Scale:          scale,
		TargetAmount:   target,
		PolicyVersion:  req.PolicyVersion,
	})
	if err != nil {
		return nil, err
	}
	return &liquidityv1.ConfigureReserveResponse{Reserve: toProtoReserve(reserve)}, nil
}

func (h *LiquidityHandler) CreateBridgeFacility(ctx context.Context, req *liquidityv1.CreateBridgeFacilityRequest) (*liquidityv1.CreateBridgeFacilityResponse, error) {
	tx, err := txFromContext(ctx)
	if err != nil {
		return nil, err
	}
	capAmount, currency, scale, err := requireMoney("cap_amount", req.CapAmount)
	if err != nil {
		return nil, err
	}
	facility, err := liquidity.CreateBridgeFacility(ctx, tx, liquidity.CreateBridgeFacilityInput{
		IdempotencyKey: req.IdempotencyKey,
		Code:           req.Code,
		ProviderName:   req.ProviderName,
		Currency:       currency,
		Scale:          scale,
		CapAmount:      capAmount,
		FeeBps:         req.FeeBps,
		PolicyVersion:  req.PolicyVersion,
	})
	if err != nil {
		return nil, err
	}
	return &liquidityv1.CreateBridgeFacilityResponse{Facility: toProtoBridgeFacility(facility)}, nil
}

func (h *LiquidityHandler) OpenBridgeTranche(ctx context.Context, req *liquidityv1.OpenBridgeTrancheRequest) (*liquidityv1.OpenBridgeTrancheResponse, error) {
	tx, err := txFromContext(ctx)
	if err != nil {
		return nil, err
	}
	principal, currency, scale, err := requireMoney("principal_amount", req.PrincipalAmount)
	if err != nil {
		return nil, err
	}
	tranche, err := liquidity.OpenBridgeTranche(ctx, tx, liquidity.OpenBridgeTrancheInput{
		IdempotencyKey:  req.IdempotencyKey,
		FacilityID:      req.FacilityId,
		PoolID:          req.PoolId,
		Currency:        currency,
		Scale:           scale,
		PrincipalAmount: principal,
		DueOn:           req.DueOn,
		PolicyVersion:   req.PolicyVersion,
	})
	if err != nil {
		return nil, err
	}
	return &liquidityv1.OpenBridgeTrancheResponse{Tranche: toProtoBridgeTranche(tranche)}, nil
}

func (h *LiquidityHandler) RepayBridgeTranche(ctx context.Context, req *liquidityv1.RepayBridgeTrancheRequest) (*liquidityv1.RepayBridgeTrancheResponse, error) {
	tx, err := txFromContext(ctx)
	if err != nil {
		return nil, err
	}
	amount, currency, scale, err := requireMoney("amount", req.Amount)
	if err != nil {
		return nil, err
	}
	tranche, err := liquidity.RepayBridgeTranche(ctx, tx, liquidity.RepayBridgeTrancheInput{
		IdempotencyKey: req.IdempotencyKey,
		TrancheID:      req.TrancheId,
		Currency:       currency,
		Scale:          scale,
		Amount:         amount,
		PolicyVersion:  req.PolicyVersion,
	})
	if err != nil {
		return nil, err
	}
	return &liquidityv1.RepayBridgeTrancheResponse{Tranche: toProtoBridgeTranche(tranche)}, nil
}

func (h *LiquidityHandler) RecordSlip(ctx context.Context, req *liquidityv1.RecordSlipRequest) (*liquidityv1.RecordSlipResponse, error) {
	tx, err := txFromContext(ctx)
	if err != nil {
		return nil, err
	}
	amount, currency, scale, err := requireMoney("slipped_amount", req.SlippedAmount)
	if err != nil {
		return nil, err
	}
	event, err := liquidity.RecordSlip(ctx, tx, liquidity.RecordSlipInput{
		IdempotencyKey: req.IdempotencyKey,
		AllocationID:   req.AllocationId,
		PoolID:         req.PoolId,
		QuotaID:        req.QuotaId,
		FromPeriod:     req.FromPeriod,
		ToPeriod:       req.ToPeriod,
		Currency:       currency,
		Scale:          scale,
		SlippedAmount:  amount,
		PolicyVersion:  req.PolicyVersion,
	})
	if err != nil {
		return nil, err
	}
	return &liquidityv1.RecordSlipResponse{SlipEvent: toProtoSlipEvent(event)}, nil
}
