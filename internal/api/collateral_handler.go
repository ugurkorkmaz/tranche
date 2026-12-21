package api

import (
	"context"
	"fmt"

	collateralv1 "github.com/ugurkorkmaz/tranche/gen/go/tranche/collateral/v1"
	"github.com/ugurkorkmaz/tranche/internal/collateral"
)

// CollateralHandler implements the generated CollateralService server.
type CollateralHandler struct {
	collateralv1.UnimplementedCollateralServiceServer
}

var _ collateralv1.CollateralServiceServer = (*CollateralHandler)(nil)

func (h *CollateralHandler) CreateCollateral(ctx context.Context, req *collateralv1.CreateCollateralRequest) (*collateralv1.CreateCollateralResponse, error) {
	tx, err := txFromContext(ctx)
	if err != nil {
		return nil, err
	}
	value, currency, scale, err := requireMoney("appraised_value", req.AppraisedValue)
	if err != nil {
		return nil, err
	}
	item, err := collateral.CreateCollateral(ctx, tx, collateral.CreateCollateralInput{
		IdempotencyKey: req.IdempotencyKey,
		QuotaID:        req.QuotaId,
		ParticipantID:  req.ParticipantId,
		CollateralType: req.CollateralType,
		Description:    req.Description,
		Currency:       currency,
		Scale:          scale,
		AppraisedValue: value,
		PolicyVersion:  req.PolicyVersion,
		BranchID:       req.BranchId,
	})
	if err != nil {
		return nil, err
	}
	return &collateralv1.CreateCollateralResponse{Collateral: toProtoCollateral(item)}, nil
}

func (h *CollateralHandler) GetCollateral(ctx context.Context, req *collateralv1.GetCollateralRequest) (*collateralv1.GetCollateralResponse, error) {
	tx, err := txFromContext(ctx)
	if err != nil {
		return nil, err
	}
	result, err := collateral.GetCollateral(ctx, tx, req.CollateralId)
	if err != nil {
		return nil, err
	}
	response := &collateralv1.GetCollateralResponse{
		Collateral: toProtoCollateral(result.Collateral),
		Valuations: make([]*collateralv1.CollateralValuation, 0, len(result.Valuations)),
	}
	for _, valuation := range result.Valuations {
		response.Valuations = append(response.Valuations, toProtoCollateralValuation(valuation))
	}
	return response, nil
}

func (h *CollateralHandler) RecordValuation(ctx context.Context, req *collateralv1.RecordValuationRequest) (*collateralv1.RecordValuationResponse, error) {
	tx, err := txFromContext(ctx)
	if err != nil {
		return nil, err
	}
	value, currency, scale, err := requireMoney("appraised_value", req.AppraisedValue)
	if err != nil {
		return nil, err
	}
	valuedAt := timeFromProto(req.ValuedAt)
	if valuedAt == nil {
		return nil, fmt.Errorf("%w: valued_at is required", ErrInvalidInput)
	}
	valuation, err := collateral.RecordValuation(ctx, tx, collateral.RecordValuationInput{
		IdempotencyKey: req.IdempotencyKey,
		CollateralID:   req.CollateralId,
		Currency:       currency,
		Scale:          scale,
		AppraisedValue: value,
		Source:         req.Source,
		ValuedAt:       *valuedAt,
	})
	if err != nil {
		return nil, err
	}
	return &collateralv1.RecordValuationResponse{Valuation: toProtoCollateralValuation(valuation)}, nil
}

func (h *CollateralHandler) OpenDefault(ctx context.Context, req *collateralv1.OpenDefaultRequest) (*collateralv1.OpenDefaultResponse, error) {
	tx, err := txFromContext(ctx)
	if err != nil {
		return nil, err
	}
	missed, currency, scale, err := requireMoney("missed_amount", req.MissedAmount)
	if err != nil {
		return nil, err
	}
	item, err := collateral.OpenDefault(ctx, tx, collateral.OpenDefaultInput{
		IdempotencyKey: req.IdempotencyKey,
		QuotaID:        req.QuotaId,
		CollateralID:   req.CollateralId,
		Currency:       currency,
		Scale:          scale,
		MissedAmount:   missed,
		PolicyVersion:  req.PolicyVersion,
		ReasonCode:     reasonCodeFromProto(req.ReasonCode),
	})
	if err != nil {
		return nil, err
	}
	return &collateralv1.OpenDefaultResponse{DefaultRecord: toProtoCollateralDefault(item)}, nil
}

func (h *CollateralHandler) RecordDefaultAction(ctx context.Context, req *collateralv1.RecordDefaultActionRequest) (*collateralv1.RecordDefaultActionResponse, error) {
	tx, err := txFromContext(ctx)
	if err != nil {
		return nil, err
	}
	action, err := collateral.RecordDefaultAction(ctx, tx, collateral.RecordDefaultActionInput{
		IdempotencyKey: req.IdempotencyKey,
		DefaultID:      req.DefaultId,
		ActionType:     defaultActionTypeFromProto(req.ActionType),
		Note:           req.Note,
		ActorRef:       req.ActorRef,
		PolicyVersion:  req.PolicyVersion,
		PerformedAt:    timeFromProto(req.PerformedAt),
	})
	if err != nil {
		return nil, err
	}
	return &collateralv1.RecordDefaultActionResponse{Action: toProtoCollateralAction(action)}, nil
}
