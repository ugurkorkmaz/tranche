package api

import (
	"context"
	"fmt"

	"github.com/ugurkorkmaz/tranche/internal/collateral"
	collateralv1 "github.com/ugurkorkmaz/tranche/internal/contracts/collateral/v1"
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
	if err := requireQuotaAccess(ctx, tx, result.Collateral.QuotaID); err != nil {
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

func (h *CollateralHandler) CreateLien(ctx context.Context, req *collateralv1.CreateLienRequest) (*collateralv1.CreateLienResponse, error) {
	tx, err := txFromContext(ctx)
	if err != nil {
		return nil, err
	}
	if _, _, _, err := requireMoney("amount", req.Amount); err != nil {
		return nil, err
	}
	collateralRecord, err := collateral.GetCollateral(ctx, tx, req.CollateralId)
	if err != nil {
		return nil, err
	}
	amount, err := requireMoneyInUnit(
		"amount", req.Amount, collateralRecord.Collateral.Currency, collateralRecord.Collateral.Scale,
	)
	if err != nil {
		return nil, err
	}
	lien, err := collateral.CreateLien(ctx, tx, collateral.CreateLienInput{
		IdempotencyKey: req.IdempotencyKey,
		CollateralID:   req.CollateralId,
		PoolID:         req.PoolId,
		Priority:       req.Priority,
		Amount:         amount,
	})
	if err != nil {
		return nil, err
	}
	return &collateralv1.CreateLienResponse{Lien: toProtoLien(lien)}, nil
}

func (h *CollateralHandler) ListLiens(ctx context.Context, req *collateralv1.ListLiensRequest) (*collateralv1.ListLiensResponse, error) {
	tx, err := txFromContext(ctx)
	if err != nil {
		return nil, err
	}
	if _, enforced, err := quotaAccessParticipant(ctx); err != nil {
		return nil, err
	} else if enforced {
		result, err := collateral.GetCollateral(ctx, tx, req.CollateralId)
		if err != nil {
			return nil, err
		}
		if err := requireQuotaAccess(ctx, tx, result.Collateral.QuotaID); err != nil {
			return nil, err
		}
	}
	items, err := collateral.ListLiens(ctx, tx, req.CollateralId)
	if err != nil {
		return nil, err
	}
	response := &collateralv1.ListLiensResponse{Liens: make([]*collateralv1.Lien, 0, len(items))}
	for _, item := range items {
		response.Liens = append(response.Liens, toProtoLien(item))
	}
	return response, nil
}

func (h *CollateralHandler) ReleaseLien(ctx context.Context, req *collateralv1.ReleaseLienRequest) (*collateralv1.ReleaseLienResponse, error) {
	tx, err := txFromContext(ctx)
	if err != nil {
		return nil, err
	}
	lien, err := collateral.ReleaseLien(ctx, tx, collateral.ReleaseLienInput{
		IdempotencyKey: req.IdempotencyKey,
		LienID:         req.LienId,
	})
	if err != nil {
		return nil, err
	}
	return &collateralv1.ReleaseLienResponse{Lien: toProtoLien(lien)}, nil
}

func (h *CollateralHandler) ReleaseCollateral(ctx context.Context, req *collateralv1.ReleaseCollateralRequest) (*collateralv1.ReleaseCollateralResponse, error) {
	tx, err := txFromContext(ctx)
	if err != nil {
		return nil, err
	}
	item, err := collateral.ReleaseCollateral(ctx, tx, collateral.ReleaseCollateralInput{
		IdempotencyKey: req.IdempotencyKey,
		CollateralID:   req.CollateralId,
	})
	if err != nil {
		return nil, err
	}
	return &collateralv1.ReleaseCollateralResponse{Collateral: toProtoCollateral(item)}, nil
}

func (h *CollateralHandler) GetDefault(ctx context.Context, req *collateralv1.GetDefaultRequest) (*collateralv1.GetDefaultResponse, error) {
	tx, err := txFromContext(ctx)
	if err != nil {
		return nil, err
	}
	item, err := collateral.GetDefault(ctx, tx, req.DefaultId)
	if err != nil {
		return nil, err
	}
	if err := requireQuotaAccess(ctx, tx, item.QuotaID); err != nil {
		return nil, err
	}
	return &collateralv1.GetDefaultResponse{DefaultRecord: toProtoCollateralDefault(item)}, nil
}

func (h *CollateralHandler) ListCollaterals(ctx context.Context, req *collateralv1.ListCollateralsRequest) (*collateralv1.ListCollateralsResponse, error) {
	tx, err := txFromContext(ctx)
	if err != nil {
		return nil, err
	}
	if req.QuotaId != "" {
		if err := requireQuotaAccess(ctx, tx, req.QuotaId); err != nil {
			return nil, err
		}
	}
	owned, filter, err := allowedQuotaSet(ctx, tx)
	if err != nil {
		return nil, err
	}
	items, err := collateral.ListCollaterals(ctx, tx, req.QuotaId)
	if err != nil {
		return nil, err
	}
	response := &collateralv1.ListCollateralsResponse{
		Collaterals: make([]*collateralv1.Collateral, 0, len(items)),
	}
	for _, item := range items {
		if filter && !owned[item.QuotaID] {
			continue
		}
		response.Collaterals = append(response.Collaterals, toProtoCollateral(item))
	}
	return response, nil
}

func (h *CollateralHandler) ListDefaults(ctx context.Context, req *collateralv1.ListDefaultsRequest) (*collateralv1.ListDefaultsResponse, error) {
	tx, err := txFromContext(ctx)
	if err != nil {
		return nil, err
	}
	if req.QuotaId != "" {
		if err := requireQuotaAccess(ctx, tx, req.QuotaId); err != nil {
			return nil, err
		}
	}
	owned, filter, err := allowedQuotaSet(ctx, tx)
	if err != nil {
		return nil, err
	}
	items, err := collateral.ListDefaults(ctx, tx, req.QuotaId)
	if err != nil {
		return nil, err
	}
	response := &collateralv1.ListDefaultsResponse{
		Defaults: make([]*collateralv1.CollateralDefault, 0, len(items)),
	}
	for _, item := range items {
		if filter && !owned[item.QuotaID] {
			continue
		}
		response.Defaults = append(response.Defaults, toProtoCollateralDefault(item))
	}
	return response, nil
}
