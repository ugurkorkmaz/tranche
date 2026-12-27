package api

import (
	"context"

	liquidityv1 "github.com/ugurkorkmaz/tranche/internal/contracts/liquidity/v1"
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

func (h *LiquidityHandler) DrawBridgeTranche(ctx context.Context, req *liquidityv1.DrawBridgeTrancheRequest) (*liquidityv1.DrawBridgeTrancheResponse, error) {
	tx, err := txFromContext(ctx)
	if err != nil {
		return nil, err
	}
	tranche, err := liquidity.DrawBridgeTranche(ctx, tx, liquidity.DrawBridgeTrancheInput{
		IdempotencyKey: req.IdempotencyKey,
		TrancheID:      req.TrancheId,
	})
	if err != nil {
		return nil, err
	}
	return &liquidityv1.DrawBridgeTrancheResponse{Tranche: toProtoBridgeTranche(tranche)}, nil
}

func (h *LiquidityHandler) ClosePeriod(ctx context.Context, req *liquidityv1.ClosePeriodRequest) (*liquidityv1.ClosePeriodResponse, error) {
	tx, err := txFromContext(ctx)
	if err != nil {
		return nil, err
	}
	currency, scale, err := requireCurrency("currency", req.Currency)
	if err != nil {
		return nil, err
	}
	result, err := liquidity.ClosePeriod(ctx, tx, liquidity.ClosePeriodInput{
		IdempotencyKey:   req.IdempotencyKey,
		PoolID:           req.PoolId,
		Period:           req.Period,
		Currency:         currency,
		Scale:            scale,
		PolicyVersion:    req.PolicyVersion,
		OpeningCash:      req.OpeningCash,
		CashIn:           req.CashIn,
		ExitsPaid:        req.ExitsPaid,
		SlipDeltaPeriods: req.SlipDeltaPeriods,
		MaxSlipCount:     req.MaxSlipCount,
		FacilityID:       req.FacilityId,
		MaxBridgeFeeBps:  req.MaxBridgeFeeBps,
		BridgeDueOn:      req.BridgeDueOn,
	})
	if err != nil {
		return nil, err
	}
	response := &liquidityv1.ClosePeriodResponse{
		PoolId:                result.PoolID,
		Period:                result.Period,
		Currency:              protoCurrency(result.Currency, result.Scale),
		PolicyVersion:         result.PolicyVersion,
		OpeningCash:           result.OpeningCash,
		CashIn:                result.CashIn,
		ExitsPaid:             result.ExitsPaid,
		ExitWithheldToReserve: result.ExitWithheldToReserve,
		ReserveUsed:           result.ReserveUsed,
		ReserveRefilled:       result.ReserveRefilled,
		BridgeDrawn:           result.BridgeDrawn,
		BridgeRepaid:          result.BridgeRepaid,
		BridgeFeesPaid:        result.BridgeFeesPaid,
		Payouts:               result.Payouts,
		ClosingCash:           result.ClosingCash,
		Conservation: &liquidityv1.ConservationReport{
			PoolId: result.Conservation.PoolID, Period: result.Conservation.Period,
			Currency:    protoCurrency(result.Conservation.Currency, result.Conservation.Scale),
			OpeningCash: result.Conservation.OpeningCash, CashIn: result.Conservation.CashIn,
			ReserveUsed: result.Conservation.ReserveUsed, BridgeDrawn: result.Conservation.BridgeDrawn,
			ExitsPaid: result.Conservation.ExitsPaid, ExitWithheldToReserve: result.Conservation.ExitWithheldToReserve,
			Payouts:      result.Conservation.Payouts,
			BridgeRepaid: result.Conservation.BridgeRepaid, BridgeFeesPaid: result.Conservation.BridgeFeesPaid,
			ReserveRefilled: result.Conservation.ReserveRefilled, ClosingCash: result.Conservation.ClosingCash,
			Difference: result.Conservation.Difference, Balanced: result.Conservation.Balanced,
		},
	}
	for _, item := range result.Funded {
		response.FundedAllocationIds = append(response.FundedAllocationIds, item.ID)
	}
	for _, item := range result.Rebalanced {
		response.RebalancedAllocationIds = append(response.RebalancedAllocationIds, item.ID)
	}
	for _, item := range result.Slipped {
		response.SlippedAllocationIds = append(response.SlippedAllocationIds, item.ID)
	}
	for _, item := range result.Held {
		response.HeldAllocationIds = append(response.HeldAllocationIds, item.ID)
	}
	for _, item := range result.SlipEvents {
		response.SlipEventIds = append(response.SlipEventIds, item.ID)
	}
	for _, item := range result.BridgeTranches {
		response.BridgeTrancheIds = append(response.BridgeTrancheIds, item.ID)
	}
	return response, nil
}

func (h *LiquidityHandler) ListBridgeFacilities(ctx context.Context, _ *liquidityv1.ListBridgeFacilitiesRequest) (*liquidityv1.ListBridgeFacilitiesResponse, error) {
	tx, err := txFromContext(ctx)
	if err != nil {
		return nil, err
	}
	items, err := liquidity.ListBridgeFacilities(ctx, tx)
	if err != nil {
		return nil, err
	}
	response := &liquidityv1.ListBridgeFacilitiesResponse{
		Facilities: make([]*liquidityv1.BridgeFacility, 0, len(items)),
	}
	for _, item := range items {
		response.Facilities = append(response.Facilities, toProtoBridgeFacility(item))
	}
	return response, nil
}
