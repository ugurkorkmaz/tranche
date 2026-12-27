package api

import (
	"context"
	"fmt"
	"strings"

	commonv1 "github.com/ugurkorkmaz/tranche/internal/contracts/common/v1"
	poolv1 "github.com/ugurkorkmaz/tranche/internal/contracts/pool/v1"
	"github.com/ugurkorkmaz/tranche/internal/policy"
	"github.com/ugurkorkmaz/tranche/internal/pool"
)

// PoolHandler implements the generated PoolService server.
type PoolHandler struct {
	poolv1.UnimplementedPoolServiceServer
	engine *policy.Engine
	gate   pool.CollateralGate
}

var _ poolv1.PoolServiceServer = (*PoolHandler)(nil)

// NewPoolHandler builds a pool service adapter.
func NewPoolHandler(engine *policy.Engine, gate pool.CollateralGate) *PoolHandler {
	return &PoolHandler{engine: engine, gate: gate}
}

func (h *PoolHandler) CreatePool(ctx context.Context, req *poolv1.CreatePoolRequest) (*poolv1.CreatePoolResponse, error) {
	tx, err := txFromContext(ctx)
	if err != nil {
		return nil, err
	}
	currency, scale, err := requireCurrency("currency", req.Currency)
	if err != nil {
		return nil, err
	}
	item, err := pool.CreatePool(ctx, tx, pool.CreatePoolInput{
		IdempotencyKey:   req.IdempotencyKey,
		Code:             req.Code,
		Name:             req.Name,
		Currency:         currency,
		Scale:            scale,
		DeliveryStrategy: deliveryStrategyFromProto(req.DeliveryStrategy),
		BranchID:         req.BranchId,
		PolicyVersion:    req.PolicyVersion,
		StartsOn:         req.StartsOn,
		EndsOn:           req.EndsOn,
	})
	if err != nil {
		return nil, err
	}
	return &poolv1.CreatePoolResponse{Pool: toProtoPool(item)}, nil
}

func (h *PoolHandler) GetPool(ctx context.Context, req *poolv1.GetPoolRequest) (*poolv1.GetPoolResponse, error) {
	tx, err := txFromContext(ctx)
	if err != nil {
		return nil, err
	}
	item, err := pool.GetPool(ctx, tx, req.PoolId)
	if err != nil {
		return nil, err
	}
	return &poolv1.GetPoolResponse{Pool: toProtoPool(item)}, nil
}

func (h *PoolHandler) CreateQuota(ctx context.Context, req *poolv1.CreateQuotaRequest) (*poolv1.CreateQuotaResponse, error) {
	tx, err := txFromContext(ctx)
	if err != nil {
		return nil, err
	}
	parentPool, err := pool.GetPool(ctx, tx, req.PoolId)
	if err != nil {
		return nil, err
	}
	target, err := requireMoneyInUnit("target_amount", req.TargetAmount, parentPool.Currency, parentPool.Scale)
	if err != nil {
		return nil, err
	}
	installment, err := requireMoneyInUnit("installment_amount", req.InstallmentAmount, parentPool.Currency, parentPool.Scale)
	if err != nil {
		return nil, err
	}
	feeFixed, err := optionalMoneyInUnit(
		"participation_fee_fixed", req.ParticipationFeeFixed, parentPool.Currency, parentPool.Scale,
	)
	if err != nil {
		return nil, err
	}
	item, err := pool.CreateQuota(ctx, tx, pool.CreateQuotaInput{
		IdempotencyKey:        req.IdempotencyKey,
		PoolID:                req.PoolId,
		QuotaNo:               req.QuotaNo,
		ParticipantID:         req.ParticipantId,
		TargetAmount:          target,
		InstallmentAmount:     installment,
		InstallmentCount:      req.InstallmentCount,
		TargetPeriod:          req.TargetPeriod,
		DeliveryStrategy:      deliveryStrategyFromProto(req.DeliveryStrategy),
		BranchID:              req.BranchId,
		PolicyVersion:         req.PolicyVersion,
		ParticipationFeeFixed: feeFixed,
		ParticipationFeeBps:   req.ParticipationFeeBps,
	})
	if err != nil {
		return nil, err
	}
	return &poolv1.CreateQuotaResponse{Quota: toProtoQuota(item)}, nil
}

func (h *PoolHandler) GetQuota(ctx context.Context, req *poolv1.GetQuotaRequest) (*poolv1.GetQuotaResponse, error) {
	tx, err := txFromContext(ctx)
	if err != nil {
		return nil, err
	}
	item, err := pool.GetQuota(ctx, tx, req.QuotaId)
	if err != nil {
		return nil, err
	}
	if err := requireParticipantAccess(ctx, item.ParticipantID); err != nil {
		return nil, err
	}
	return &poolv1.GetQuotaResponse{Quota: toProtoQuota(item)}, nil
}

func (h *PoolHandler) RunDraw(ctx context.Context, req *poolv1.RunDrawRequest) (*poolv1.RunDrawResponse, error) {
	tx, err := txFromContext(ctx)
	if err != nil {
		return nil, err
	}
	item, err := pool.RunDraw(ctx, tx, pool.DrawInput{
		IdempotencyKey: req.IdempotencyKey,
		PoolID:         req.PoolId,
		Period:         req.Period,
		DrawNo:         req.DrawNo,
		Seed:           req.Seed,
		Algorithm:      req.Algorithm,
		PolicyVersion:  req.PolicyVersion,
	})
	if err != nil {
		return nil, err
	}
	return &poolv1.RunDrawResponse{Draw: toProtoDraw(item)}, nil
}

func (h *PoolHandler) CreateAllocation(ctx context.Context, req *poolv1.CreateAllocationRequest) (*poolv1.CreateAllocationResponse, error) {
	tx, err := txFromContext(ctx)
	if err != nil {
		return nil, err
	}
	if req.Plan == nil {
		return nil, fmt.Errorf("%w: plan is required", ErrInvalidInput)
	}
	if req.Plan.FundingMix == nil {
		return nil, fmt.Errorf("%w: plan.funding_mix is required", ErrInvalidInput)
	}
	quota, err := pool.GetQuota(ctx, tx, req.Plan.QuotaId)
	if err != nil {
		return nil, err
	}
	amount, err := requireMoneyInUnit("plan.amount", req.Plan.Amount, quota.Currency, quota.Scale)
	if err != nil {
		return nil, err
	}
	reserve, err := optionalMoneyInUnit("plan.funding_mix.reserve", req.Plan.FundingMix.Reserve, quota.Currency, quota.Scale)
	if err != nil {
		return nil, err
	}
	bridge, err := optionalMoneyInUnit("plan.funding_mix.bridge", req.Plan.FundingMix.Bridge, quota.Currency, quota.Scale)
	if err != nil {
		return nil, err
	}
	slipped, err := optionalMoneyInUnit("plan.funding_mix.slipped", req.Plan.FundingMix.Slipped, quota.Currency, quota.Scale)
	if err != nil {
		return nil, err
	}
	hold, err := optionalMoneyInUnit("plan.funding_mix.hold", req.Plan.FundingMix.Hold, quota.Currency, quota.Scale)
	if err != nil {
		return nil, err
	}
	cash, err := optionalMoneyInUnit("plan.funding_mix.cash", req.Plan.FundingMix.Cash, quota.Currency, quota.Scale)
	if err != nil {
		return nil, err
	}
	item, err := pool.CreateAllocation(ctx, tx, h.engine, h.gate, pool.CreateAllocationInput{
		IdempotencyKey: req.IdempotencyKey,
		Plan: pool.AllocationPlan{
			QuotaID:  req.Plan.QuotaId,
			Period:   req.Plan.Period,
			Currency: quota.Currency,
			Scale:    quota.Scale,
			Amount:   amount,
			FundingMix: pool.FundingMix{
				Reserve: reserve,
				Bridge:  bridge,
				Slipped: slipped,
				Hold:    hold,
				Cash:    cash,
			},
		},
		DrawEntryID: req.DrawEntryId,
		Actor:       policyActor(ctx),
	})
	if err != nil {
		return nil, err
	}
	return &poolv1.CreateAllocationResponse{
		Allocation:        toProtoAllocation(item),
		EvaluationTraceId: item.EvaluationTraceID,
	}, nil
}

func (h *PoolHandler) ReviseQuota(ctx context.Context, req *poolv1.ReviseQuotaRequest) (*poolv1.ReviseQuotaResponse, error) {
	tx, err := txFromContext(ctx)
	if err != nil {
		return nil, err
	}
	quota, err := pool.GetQuota(ctx, tx, req.QuotaId)
	if err != nil {
		return nil, err
	}
	newTarget, err := requireMoneyInUnit("new_target_amount", req.NewTargetAmount, quota.Currency, quota.Scale)
	if err != nil {
		return nil, err
	}
	newInstallment, err := requireMoneyInUnit("new_installment_amount", req.NewInstallmentAmount, quota.Currency, quota.Scale)
	if err != nil {
		return nil, err
	}
	result, err := pool.ReviseQuota(ctx, tx, h.engine, pool.ReviseQuotaInput{
		IdempotencyKey:       req.IdempotencyKey,
		QuotaID:              req.QuotaId,
		EffectivePeriod:      req.EffectivePeriod,
		NewTargetAmount:      newTarget,
		NewInstallmentAmount: newInstallment,
		NewTermMonths:        req.NewTermMonths,
		Actor:                policyActor(ctx),
	})
	if err != nil {
		return nil, err
	}
	return &poolv1.ReviseQuotaResponse{
		Revision:          toProtoRevision(result.Revision),
		Quota:             toProtoQuota(result.Quota),
		EvaluationTraceId: result.EvaluationTraceID,
	}, nil
}

func (h *PoolHandler) RequestExit(ctx context.Context, req *poolv1.RequestExitRequest) (*poolv1.RequestExitResponse, error) {
	tx, err := txFromContext(ctx)
	if err != nil {
		return nil, err
	}
	if err := requireQuotaAccess(ctx, tx, req.QuotaId); err != nil {
		return nil, err
	}
	quota, err := pool.GetQuota(ctx, tx, req.QuotaId)
	if err != nil {
		return nil, err
	}
	principal, err := requireMoneyInUnit("principal_base", req.PrincipalBase, quota.Currency, quota.Scale)
	if err != nil {
		return nil, err
	}
	withheld, err := requireMoneyInUnit("withheld_amount", req.WithheldAmount, quota.Currency, quota.Scale)
	if err != nil {
		return nil, err
	}
	settlement, err := requireMoneyInUnit("settlement_amount", req.SettlementAmount, quota.Currency, quota.Scale)
	if err != nil {
		return nil, err
	}
	result, err := pool.RequestExit(ctx, tx, h.gate, pool.RequestExitInput{
		IdempotencyKey:     req.IdempotencyKey,
		QuotaID:            req.QuotaId,
		SettlementMode:     settlementModeFromProto(req.SettlementMode),
		InstallmentTrigger: installmentTriggerFromProto(req.InstallmentTrigger),
		MaxMonths:          req.MaxMonths,
		PrincipalBase:      principal,
		WithheldAmount:     withheld,
		SettlementAmount:   settlement,
		PolicyVersion:      req.PolicyVersion,
	})
	if err != nil {
		return nil, err
	}
	// Re-check after the command locks the quota row; a failed check rolls the
	// whole request transaction back.
	if err := requireQuotaAccess(ctx, tx, req.QuotaId); err != nil {
		return nil, err
	}
	return &poolv1.RequestExitResponse{Exit: toProtoExit(result)}, nil
}

func (h *PoolHandler) SettleExitInstallment(ctx context.Context, req *poolv1.SettleExitInstallmentRequest) (*poolv1.SettleExitInstallmentResponse, error) {
	tx, err := txFromContext(ctx)
	if err != nil {
		return nil, err
	}
	result, err := pool.SettleExitInstallment(ctx, tx, pool.SettleExitInstallmentInput{
		IdempotencyKey: req.IdempotencyKey,
		ExitID:         req.ExitId,
		InstallmentNo:  req.InstallmentNo,
		PaidAt:         timeFromProto(req.PaidAt),
	})
	if err != nil {
		return nil, err
	}
	return &poolv1.SettleExitInstallmentResponse{Exit: toProtoExit(result)}, nil
}

func (h *PoolHandler) TransferQuota(ctx context.Context, req *poolv1.TransferQuotaRequest) (*poolv1.TransferQuotaResponse, error) {
	tx, err := txFromContext(ctx)
	if err != nil {
		return nil, err
	}
	if err := requireQuotaAccess(ctx, tx, req.QuotaId); err != nil {
		return nil, err
	}
	quota, err := pool.GetQuota(ctx, tx, req.QuotaId)
	if err != nil {
		return nil, err
	}
	fee, err := requireMoneyInUnit("transfer_fee", req.TransferFee, quota.Currency, quota.Scale)
	if err != nil {
		return nil, err
	}
	result, err := pool.TransferQuota(ctx, tx, h.engine, h.gate, pool.TransferQuotaInput{
		IdempotencyKey:  req.IdempotencyKey,
		QuotaID:         req.QuotaId,
		ToParticipantID: req.ToParticipantId,
		TransferFee:     fee,
		FeePayer:        feePayerFromProto(req.FeePayer),
		Actor:           policyActor(ctx),
	})
	if err != nil {
		return nil, err
	}
	// The transfer command locked the quota row before changing its owner.
	// Verify the locked owner was the member and roll back otherwise.
	if err := requireParticipantAccess(ctx, result.Transfer.FromParticipantID); err != nil {
		return nil, err
	}
	return &poolv1.TransferQuotaResponse{
		Transfer:          toProtoTransfer(result.Transfer),
		Quota:             toProtoQuota(result.Quota),
		EvaluationTraceId: result.EvaluationTraceID,
	}, nil
}

func (h *PoolHandler) ActivatePool(ctx context.Context, req *poolv1.ActivatePoolRequest) (*poolv1.ActivatePoolResponse, error) {
	tx, err := txFromContext(ctx)
	if err != nil {
		return nil, err
	}
	item, err := pool.ActivatePool(ctx, tx, pool.PoolActionInput{
		IdempotencyKey: req.IdempotencyKey,
		PoolID:         req.PoolId,
	})
	if err != nil {
		return nil, err
	}
	return &poolv1.ActivatePoolResponse{Pool: toProtoPool(item)}, nil
}

func (h *PoolHandler) ClosePool(ctx context.Context, req *poolv1.ClosePoolRequest) (*poolv1.ClosePoolResponse, error) {
	tx, err := txFromContext(ctx)
	if err != nil {
		return nil, err
	}
	item, err := pool.ClosePool(ctx, tx, pool.PoolActionInput{
		IdempotencyKey: req.IdempotencyKey,
		PoolID:         req.PoolId,
	})
	if err != nil {
		return nil, err
	}
	return &poolv1.ClosePoolResponse{Pool: toProtoPool(item)}, nil
}

func (h *PoolHandler) TransitionQuotaState(ctx context.Context, req *poolv1.TransitionQuotaStateRequest) (*poolv1.TransitionQuotaStateResponse, error) {
	tx, err := txFromContext(ctx)
	if err != nil {
		return nil, err
	}
	item, err := pool.TransitionQuotaState(ctx, tx, pool.QuotaTransitionInput{
		IdempotencyKey: req.IdempotencyKey,
		QuotaID:        req.QuotaId,
		TargetState:    quotaStateFromProto(req.TargetState),
	})
	if err != nil {
		return nil, err
	}
	return &poolv1.TransitionQuotaStateResponse{Quota: toProtoQuota(item)}, nil
}

func (h *PoolHandler) ListSchedules(ctx context.Context, req *poolv1.ListSchedulesRequest) (*poolv1.ListSchedulesResponse, error) {
	tx, err := txFromContext(ctx)
	if err != nil {
		return nil, err
	}
	if err := requireQuotaAccess(ctx, tx, req.QuotaId); err != nil {
		return nil, err
	}
	items, err := pool.ListSchedules(ctx, tx, req.QuotaId)
	if err != nil {
		return nil, err
	}
	response := &poolv1.ListSchedulesResponse{Schedules: make([]*poolv1.Schedule, 0, len(items))}
	for _, item := range items {
		response.Schedules = append(response.Schedules, toProtoSchedule(item))
	}
	return response, nil
}

func (h *PoolHandler) GetDraw(ctx context.Context, req *poolv1.GetDrawRequest) (*poolv1.GetDrawResponse, error) {
	tx, err := txFromContext(ctx)
	if err != nil {
		return nil, err
	}
	item, err := pool.GetDraw(ctx, tx, req.DrawId)
	if err != nil {
		return nil, err
	}
	return &poolv1.GetDrawResponse{Draw: toProtoDraw(item)}, nil
}

func (h *PoolHandler) GetAllocation(ctx context.Context, req *poolv1.GetAllocationRequest) (*poolv1.GetAllocationResponse, error) {
	tx, err := txFromContext(ctx)
	if err != nil {
		return nil, err
	}
	item, err := pool.GetAllocation(ctx, tx, req.AllocationId)
	if err != nil {
		return nil, err
	}
	if err := requireQuotaAccess(ctx, tx, item.QuotaID); err != nil {
		return nil, err
	}
	return &poolv1.GetAllocationResponse{Allocation: toProtoAllocation(item)}, nil
}

func (h *PoolHandler) GetExit(ctx context.Context, req *poolv1.GetExitRequest) (*poolv1.GetExitResponse, error) {
	tx, err := txFromContext(ctx)
	if err != nil {
		return nil, err
	}
	item, err := pool.GetExit(ctx, tx, req.ExitId)
	if err != nil {
		return nil, err
	}
	if err := requireQuotaAccess(ctx, tx, item.QuotaID); err != nil {
		return nil, err
	}
	return &poolv1.GetExitResponse{Exit: toProtoExit(item)}, nil
}

func (h *PoolHandler) GetTransfer(ctx context.Context, req *poolv1.GetTransferRequest) (*poolv1.GetTransferResponse, error) {
	tx, err := txFromContext(ctx)
	if err != nil {
		return nil, err
	}
	item, err := pool.GetTransfer(ctx, tx, req.TransferId)
	if err != nil {
		return nil, err
	}
	if err := requireQuotaAccess(ctx, tx, item.QuotaID); err != nil {
		return nil, err
	}
	return &poolv1.GetTransferResponse{Transfer: toProtoTransfer(item)}, nil
}

func (h *PoolHandler) RecordQuotaPayment(ctx context.Context, req *poolv1.RecordQuotaPaymentRequest) (*poolv1.RecordQuotaPaymentResponse, error) {
	tx, err := txFromContext(ctx)
	if err != nil {
		return nil, err
	}
	result, err := pool.RecordPayment(ctx, tx, pool.RecordPaymentInput{
		IdempotencyKey: req.IdempotencyKey,
		QuotaID:        req.QuotaId,
		PeriodNo:       req.PeriodNo,
		PaidAt:         timeFromProto(req.PaidAt),
		PolicyVersion:  req.PolicyVersion,
		Reference:      req.Reference,
	})
	if err != nil {
		return nil, err
	}
	return &poolv1.RecordQuotaPaymentResponse{
		Payment:  toProtoQuotaPayment(result.Payment),
		Quota:    toProtoQuota(result.Quota),
		Schedule: toProtoSchedule(result.Schedule),
	}, nil
}

func (h *PoolHandler) ListPools(ctx context.Context, req *poolv1.ListPoolsRequest) (*poolv1.ListPoolsResponse, error) {
	tx, err := txFromContext(ctx)
	if err != nil {
		return nil, err
	}
	status := poolStatusFromProto(req.Status)
	if req.Status != poolv1.PoolStatus_POOL_STATUS_UNSPECIFIED && status == "" {
		return nil, fmt.Errorf("%w: unknown pool status", ErrInvalidInput)
	}
	items, err := pool.ListPools(ctx, tx, pool.ListPoolsInput{Status: status})
	if err != nil {
		return nil, err
	}
	response := &poolv1.ListPoolsResponse{Pools: make([]*poolv1.Pool, 0, len(items))}
	for _, item := range items {
		response.Pools = append(response.Pools, toProtoPool(item))
	}
	return response, nil
}

func (h *PoolHandler) ListQuotas(ctx context.Context, req *poolv1.ListQuotasRequest) (*poolv1.ListQuotasResponse, error) {
	tx, err := txFromContext(ctx)
	if err != nil {
		return nil, err
	}
	state := quotaStateFromProto(req.State)
	if req.State != poolv1.QuotaState_QUOTA_STATE_UNSPECIFIED && state == "" {
		return nil, fmt.Errorf("%w: unknown quota state", ErrInvalidInput)
	}
	participantID := req.ParticipantId
	if memberID, enforced, err := quotaAccessParticipant(ctx); err != nil {
		return nil, err
	} else if enforced {
		if strings.TrimSpace(participantID) != "" && !strings.EqualFold(strings.TrimSpace(participantID), memberID) {
			return nil, fmt.Errorf("%w: quota belongs to another participant", ErrPermissionDenied)
		}
		participantID = memberID
	}
	items, err := pool.ListQuotas(ctx, tx, pool.ListQuotasInput{
		PoolID:        req.PoolId,
		ParticipantID: participantID,
		State:         state,
	})
	if err != nil {
		return nil, err
	}
	response := &poolv1.ListQuotasResponse{Quotas: make([]*poolv1.Quota, 0, len(items))}
	for _, item := range items {
		response.Quotas = append(response.Quotas, toProtoQuota(item))
	}
	return response, nil
}

func (h *PoolHandler) ListAllocations(ctx context.Context, req *poolv1.ListAllocationsRequest) (*poolv1.ListAllocationsResponse, error) {
	tx, err := txFromContext(ctx)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(req.QuotaId) != "" {
		if err := requireQuotaAccess(ctx, tx, req.QuotaId); err != nil {
			return nil, err
		}
	}
	owned, filter, err := allowedQuotaSet(ctx, tx)
	if err != nil {
		return nil, err
	}
	items, err := pool.ListAllocations(ctx, tx, pool.ListAllocationsInput{
		PoolID:  req.PoolId,
		QuotaID: req.QuotaId,
	})
	if err != nil {
		return nil, err
	}
	response := &poolv1.ListAllocationsResponse{Allocations: make([]*poolv1.PoolAllocation, 0, len(items))}
	for _, item := range items {
		if filter && !owned[item.QuotaID] {
			continue
		}
		response.Allocations = append(response.Allocations, toProtoAllocation(item))
	}
	return response, nil
}

type campaignRequestFields struct {
	code                  string
	name                  string
	description           string
	productType           string
	currency              string
	scale                 int32
	termMonths            int32
	installmentAmount     int64
	targetAmount          int64
	targetPeriod          int32
	deliveryStrategy      string
	splitCount            int32
	earlyExitAllowed      bool
	transferAllowed       bool
	revisionAllowed       bool
	reserveTarget         int64
	bridgeCap             int64
	bridgeFeeBps          int32
	participationFeeFixed int64
	participationFeeBps   int32
	policyVersion         string
}

// requireMoneyInUnit validates that a required Money field carries explicit
// unit metadata matching the authoritative persisted currency and scale.
func requireMoneyInUnit(field string, money *commonv1.Money, currency string, scale int32) (int64, error) {
	value, moneyCurrency, moneyScale, err := requireMoney(field, money)
	if err != nil {
		return 0, err
	}
	if moneyCurrency == "" {
		return 0, fmt.Errorf("%w: %s.currency is required", ErrInvalidInput, field)
	}
	if moneyScale < 0 || moneyScale > 9 {
		return 0, fmt.Errorf("%w: %s.scale must be between 0 and 9", ErrInvalidInput, field)
	}
	if moneyCurrency != currency || moneyScale != scale {
		return 0, fmt.Errorf(
			"%w: %s currency/scale %s/%d must match %s/%d",
			ErrInvalidInput, field, moneyCurrency, moneyScale, currency, scale,
		)
	}
	return value, nil
}

// optionalMoneyInUnit behaves like requireMoneyInUnit but allows a nil Money,
// which represents zero for optional fields.
func optionalMoneyInUnit(field string, money *commonv1.Money, currency string, scale int32) (int64, error) {
	if money == nil {
		return 0, nil
	}
	return requireMoneyInUnit(field, money, currency, scale)
}

func requireCampaignMoney(field string, money *commonv1.Money, currency string, scale int32) (int64, error) {
	value, moneyCurrency, moneyScale, err := requireMoney(field, money)
	if err != nil {
		return 0, err
	}
	if strings.ToUpper(strings.TrimSpace(moneyCurrency)) != currency || moneyScale != scale {
		return 0, fmt.Errorf(
			"%w: %s currency/scale must match campaign currency %s/%d",
			ErrInvalidInput, field, currency, scale,
		)
	}
	return value, nil
}

func campaignFieldsFromProto(
	code, name, description, productType string,
	spec *commonv1.CurrencySpec,
	termMonths int32,
	installment, target *commonv1.Money,
	targetPeriod int32,
	strategy poolv1.DeliveryStrategy,
	splitCount int32,
	earlyExitAllowed, transferAllowed, revisionAllowed bool,
	reserveTarget, bridgeCap *commonv1.Money,
	bridgeFeeBps int32,
	participationFeeFixed *commonv1.Money,
	participationFeeBps int32,
	policyVersion string,
) (campaignRequestFields, error) {
	currency, scale, err := requireCurrency("currency", spec)
	if err != nil {
		return campaignRequestFields{}, err
	}
	currency = strings.ToUpper(strings.TrimSpace(currency))
	installmentValue, err := requireCampaignMoney("installment_amount", installment, currency, scale)
	if err != nil {
		return campaignRequestFields{}, err
	}
	targetValue, err := requireCampaignMoney("target_amount", target, currency, scale)
	if err != nil {
		return campaignRequestFields{}, err
	}
	reserveValue, err := requireCampaignMoney("reserve_target", reserveTarget, currency, scale)
	if err != nil {
		return campaignRequestFields{}, err
	}
	bridgeValue, err := requireCampaignMoney("bridge_cap", bridgeCap, currency, scale)
	if err != nil {
		return campaignRequestFields{}, err
	}
	var feeFixedValue int64
	if participationFeeFixed != nil {
		feeFixedValue, err = requireCampaignMoney(
			"participation_fee_fixed", participationFeeFixed, currency, scale,
		)
		if err != nil {
			return campaignRequestFields{}, err
		}
	}
	return campaignRequestFields{
		code:                  code,
		name:                  name,
		description:           description,
		productType:           productType,
		currency:              currency,
		scale:                 scale,
		termMonths:            termMonths,
		installmentAmount:     installmentValue,
		targetAmount:          targetValue,
		targetPeriod:          targetPeriod,
		deliveryStrategy:      deliveryStrategyFromProto(strategy),
		splitCount:            splitCount,
		earlyExitAllowed:      earlyExitAllowed,
		transferAllowed:       transferAllowed,
		revisionAllowed:       revisionAllowed,
		reserveTarget:         reserveValue,
		bridgeCap:             bridgeValue,
		bridgeFeeBps:          bridgeFeeBps,
		participationFeeFixed: feeFixedValue,
		participationFeeBps:   participationFeeBps,
		policyVersion:         policyVersion,
	}, nil
}

func (h *PoolHandler) CreateCampaign(ctx context.Context, req *poolv1.CreateCampaignRequest) (*poolv1.CreateCampaignResponse, error) {
	tx, err := txFromContext(ctx)
	if err != nil {
		return nil, err
	}
	fields, err := campaignFieldsFromProto(
		req.Code, req.Name, req.Description, req.ProductType,
		req.Currency, req.TermMonths, req.InstallmentAmount, req.TargetAmount,
		req.TargetPeriod, req.DeliveryStrategy, req.SplitCount,
		req.EarlyExitAllowed, req.TransferAllowed, req.RevisionAllowed,
		req.ReserveTarget, req.BridgeCap, req.BridgeFeeBps,
		req.ParticipationFeeFixed, req.ParticipationFeeBps, req.PolicyVersion,
	)
	if err != nil {
		return nil, err
	}
	item, err := pool.CreateCampaign(ctx, tx, pool.CreateCampaignInput{
		IdempotencyKey:        req.IdempotencyKey,
		Code:                  fields.code,
		Name:                  fields.name,
		Description:           fields.description,
		ProductType:           fields.productType,
		Currency:              fields.currency,
		Scale:                 fields.scale,
		TermMonths:            fields.termMonths,
		InstallmentAmount:     fields.installmentAmount,
		TargetAmount:          fields.targetAmount,
		TargetPeriod:          fields.targetPeriod,
		DeliveryStrategy:      fields.deliveryStrategy,
		SplitCount:            fields.splitCount,
		EarlyExitAllowed:      fields.earlyExitAllowed,
		TransferAllowed:       fields.transferAllowed,
		RevisionAllowed:       fields.revisionAllowed,
		ReserveTarget:         fields.reserveTarget,
		BridgeCap:             fields.bridgeCap,
		BridgeFeeBps:          fields.bridgeFeeBps,
		ParticipationFeeFixed: fields.participationFeeFixed,
		ParticipationFeeBps:   fields.participationFeeBps,
		PolicyVersion:         fields.policyVersion,
	})
	if err != nil {
		return nil, err
	}
	return &poolv1.CreateCampaignResponse{Campaign: toProtoCampaign(item)}, nil
}

func (h *PoolHandler) UpdateCampaign(ctx context.Context, req *poolv1.UpdateCampaignRequest) (*poolv1.UpdateCampaignResponse, error) {
	tx, err := txFromContext(ctx)
	if err != nil {
		return nil, err
	}
	fields, err := campaignFieldsFromProto(
		req.Code, req.Name, req.Description, req.ProductType,
		req.Currency, req.TermMonths, req.InstallmentAmount, req.TargetAmount,
		req.TargetPeriod, req.DeliveryStrategy, req.SplitCount,
		req.EarlyExitAllowed, req.TransferAllowed, req.RevisionAllowed,
		req.ReserveTarget, req.BridgeCap, req.BridgeFeeBps,
		req.ParticipationFeeFixed, req.ParticipationFeeBps, req.PolicyVersion,
	)
	if err != nil {
		return nil, err
	}
	item, err := pool.UpdateCampaign(ctx, tx, pool.UpdateCampaignInput{
		IdempotencyKey:        req.IdempotencyKey,
		CampaignID:            req.CampaignId,
		Code:                  fields.code,
		Name:                  fields.name,
		Description:           fields.description,
		ProductType:           fields.productType,
		Currency:              fields.currency,
		Scale:                 fields.scale,
		TermMonths:            fields.termMonths,
		InstallmentAmount:     fields.installmentAmount,
		TargetAmount:          fields.targetAmount,
		TargetPeriod:          fields.targetPeriod,
		DeliveryStrategy:      fields.deliveryStrategy,
		SplitCount:            fields.splitCount,
		EarlyExitAllowed:      fields.earlyExitAllowed,
		TransferAllowed:       fields.transferAllowed,
		RevisionAllowed:       fields.revisionAllowed,
		ReserveTarget:         fields.reserveTarget,
		BridgeCap:             fields.bridgeCap,
		BridgeFeeBps:          fields.bridgeFeeBps,
		ParticipationFeeFixed: fields.participationFeeFixed,
		ParticipationFeeBps:   fields.participationFeeBps,
		PolicyVersion:         fields.policyVersion,
	})
	if err != nil {
		return nil, err
	}
	return &poolv1.UpdateCampaignResponse{Campaign: toProtoCampaign(item)}, nil
}

func (h *PoolHandler) GetCampaign(ctx context.Context, req *poolv1.GetCampaignRequest) (*poolv1.GetCampaignResponse, error) {
	tx, err := txFromContext(ctx)
	if err != nil {
		return nil, err
	}
	item, err := pool.GetCampaign(ctx, tx, req.CampaignId)
	if err != nil {
		return nil, err
	}
	return &poolv1.GetCampaignResponse{Campaign: toProtoCampaign(item)}, nil
}

func (h *PoolHandler) ListCampaigns(ctx context.Context, req *poolv1.ListCampaignsRequest) (*poolv1.ListCampaignsResponse, error) {
	tx, err := txFromContext(ctx)
	if err != nil {
		return nil, err
	}
	status := campaignStatusFromProto(req.Status)
	if req.Status != poolv1.CampaignStatus_CAMPAIGN_STATUS_UNSPECIFIED && status == "" {
		return nil, fmt.Errorf("%w: unknown campaign status", ErrInvalidInput)
	}
	items, err := pool.ListCampaigns(ctx, tx, pool.ListCampaignsInput{Status: status})
	if err != nil {
		return nil, err
	}
	response := &poolv1.ListCampaignsResponse{
		Campaigns: make([]*poolv1.Campaign, 0, len(items)),
	}
	for _, item := range items {
		response.Campaigns = append(response.Campaigns, toProtoCampaign(item))
	}
	return response, nil
}

func (h *PoolHandler) ActivateCampaign(ctx context.Context, req *poolv1.ActivateCampaignRequest) (*poolv1.ActivateCampaignResponse, error) {
	tx, err := txFromContext(ctx)
	if err != nil {
		return nil, err
	}
	item, err := pool.ActivateCampaign(ctx, tx, pool.CampaignActionInput{
		IdempotencyKey: req.IdempotencyKey,
		CampaignID:     req.CampaignId,
	})
	if err != nil {
		return nil, err
	}
	return &poolv1.ActivateCampaignResponse{Campaign: toProtoCampaign(item)}, nil
}

func (h *PoolHandler) ArchiveCampaign(ctx context.Context, req *poolv1.ArchiveCampaignRequest) (*poolv1.ArchiveCampaignResponse, error) {
	tx, err := txFromContext(ctx)
	if err != nil {
		return nil, err
	}
	item, err := pool.ArchiveCampaign(ctx, tx, pool.CampaignActionInput{
		IdempotencyKey: req.IdempotencyKey,
		CampaignID:     req.CampaignId,
	})
	if err != nil {
		return nil, err
	}
	return &poolv1.ArchiveCampaignResponse{Campaign: toProtoCampaign(item)}, nil
}

func (h *PoolHandler) GetParticipationFeeSummary(ctx context.Context, req *poolv1.GetParticipationFeeSummaryRequest) (*poolv1.GetParticipationFeeSummaryResponse, error) {
	tx, err := txFromContext(ctx)
	if err != nil {
		return nil, err
	}
	items, err := pool.GetParticipationFeeSummary(ctx, tx, req.PoolId)
	if err != nil {
		return nil, err
	}
	response := &poolv1.GetParticipationFeeSummaryResponse{
		Items: make([]*poolv1.ParticipationFeeSummary, 0, len(items)),
	}
	for _, item := range items {
		response.Items = append(response.Items, toProtoParticipationFeeSummary(item))
	}
	return response, nil
}
