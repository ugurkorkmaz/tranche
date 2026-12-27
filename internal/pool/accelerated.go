package pool

import (
	"context"
	"fmt"
	"strings"

	commonv1 "github.com/ugurkorkmaz/tranche/internal/contracts/common/v1"
	policyv1 "github.com/ugurkorkmaz/tranche/internal/contracts/policy/v1"
	"github.com/ugurkorkmaz/tranche/internal/database"
	"github.com/ugurkorkmaz/tranche/internal/policy"
)

// PlanAccelerated evaluates an accelerated-delivery policy rule inside a
// caller-owned command transaction. Approved rules create and persist a
// hold-funded allocation; rejected rules write only the evaluation trace.
func PlanAccelerated(ctx context.Context, tx *database.Tx, engine *policy.Engine, gate CollateralGate, input AcceleratedPlanInput) (AcceleratedPlanResult, error) {
	ledgerTx, poolTx, err := poolScopes(tx)
	if err != nil {
		return AcceleratedPlanResult{}, err
	}
	if engine == nil {
		return AcceleratedPlanResult{}, fmt.Errorf("%w: policy engine is required", ErrInvalidInput)
	}
	if gate == nil {
		return AcceleratedPlanResult{}, fmt.Errorf("%w: collateral gate is required", ErrInvalidInput)
	}
	key, err := validateIdempotencyKey(input.IdempotencyKey)
	if err != nil {
		return AcceleratedPlanResult{}, err
	}
	quotaID := strings.TrimSpace(input.QuotaID)
	if err := validateUUID("quota_id", quotaID); err != nil {
		return AcceleratedPlanResult{}, err
	}
	if input.Period <= 0 {
		return AcceleratedPlanResult{}, fmt.Errorf("%w: period must be positive", ErrInvalidPlan)
	}
	actor := normalizePolicyActor(input.Actor)
	claim, err := claimCommand(ctx, ledgerTx, ScopePlanAccelerated, key, struct {
		QuotaID      string `json:"quota_id"`
		Period       int32  `json:"period"`
		ActorSubject string `json:"actor_subject"`
	}{
		QuotaID:      quotaID,
		Period:       input.Period,
		ActorSubject: actor.Subject,
	})
	if err != nil {
		return AcceleratedPlanResult{}, err
	}
	if claim.Replay != nil {
		result, err := replayResult[AcceleratedPlanResult](claim)
		if err != nil {
			return AcceleratedPlanResult{}, err
		}
		result.Replayed = true
		return result, nil
	}

	poolID, err := poolIDForQuota(ctx, poolTx, quotaID)
	if err != nil {
		return AcceleratedPlanResult{}, err
	}
	parentPool, poolLedger, err := lockPoolForCommand(ctx, poolTx, ledgerTx, poolID)
	if err != nil {
		return AcceleratedPlanResult{}, err
	}
	quota, err := loadQuota(ctx, poolTx, quotaID, true)
	if err != nil {
		return AcceleratedPlanResult{}, err
	}
	if parentPool.Status != PoolStatusActive {
		return AcceleratedPlanResult{}, fmt.Errorf("%w: pool %s is %s", ErrPoolNotActive, quota.PoolID, parentPool.Status)
	}
	if input.Period < poolLedger.OpenPeriod {
		return AcceleratedPlanResult{}, fmt.Errorf(
			"%w: period %d is closed; pool %s open period is %d",
			ErrInvalidPlan, input.Period, parentPool.ID, poolLedger.OpenPeriod,
		)
	}
	if quota.State != QuotaStateActive && quota.State != QuotaStateEligible {
		return AcceleratedPlanResult{}, fmt.Errorf(
			"%w: quota %s is %s and cannot use accelerated delivery",
			ErrInvalidTransition, quota.ID, quota.State,
		)
	}

	evaluation, err := evaluateBoundMutation(ctx, tx, engine, actor, policy.OperationAllocation, poolLedger.OpenPeriod, parentPool, quota,
		&policyv1.EvalMutationContext{
			Operation:   policy.OperationAllocation,
			Period:      input.Period,
			Amount:      poolMoney(quota.Currency, quota.Scale, quota.TargetAmount),
			FundingHold: poolMoney(quota.Currency, quota.Scale, quota.TargetAmount),
		},
	)
	if err != nil {
		return AcceleratedPlanResult{}, err
	}

	if !evaluation.Result {
		result := AcceleratedPlanResult{
			Approved:          false,
			ReasonCode:        ReasonCodePolicyRejected,
			PolicyVersion:     evaluation.PolicyVersion,
			EvaluationTraceID: evaluation.TraceID,
		}
		if err := completeCommand(ctx, ledgerTx, ScopePlanAccelerated, key, statusOK, result); err != nil {
			return AcceleratedPlanResult{}, err
		}
		return result, nil
	}
	if err := gate.VerifyDeliveryCollateral(ctx, tx, DeliveryCollateralCheckInput{
		Pool:   parentPool,
		Quota:  quota,
		Period: input.Period,
		Amount: quota.TargetAmount,
	}); err != nil {
		return AcceleratedPlanResult{}, fmt.Errorf("%w: %w", ErrCollateralNotVerified, err)
	}

	plan, err := validateAllocationPlan(AllocationPlan{
		QuotaID:       quota.ID,
		Period:        input.Period,
		Currency:      quota.Currency,
		Scale:         quota.Scale,
		Amount:        quota.TargetAmount,
		FundingMix:    FundingMix{Hold: quota.TargetAmount},
		Conditions:    allocationConditions(quota.DeliveryStrategy, evaluation.TraceID),
		PolicyVersion: evaluation.PolicyVersion,
		ReasonCode:    ReasonCodeAcceleratedDelivery,
	})
	if err != nil {
		return AcceleratedPlanResult{}, err
	}
	allocation, err := insertAllocationRow(ctx, poolTx, plan, quota.PoolID, "")
	if err != nil {
		return AcceleratedPlanResult{}, err
	}
	allocation.EvaluationTraceID = evaluation.TraceID
	result := AcceleratedPlanResult{
		Approved:          true,
		ReasonCode:        ReasonCodeAcceleratedDelivery,
		PolicyVersion:     evaluation.PolicyVersion,
		EvaluationTraceID: evaluation.TraceID,
		Allocation:        &allocation,
	}
	if err := completeCommand(ctx, ledgerTx, ScopePlanAccelerated, key, statusCreated, result); err != nil {
		return AcceleratedPlanResult{}, err
	}
	return result, nil
}

func poolMoney(currency string, scale int32, amount int64) *commonv1.Money {
	return &commonv1.Money{Currency: currency, Amount: amount, Scale: scale}
}
