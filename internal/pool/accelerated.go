package pool

import (
	"context"
	"crypto/sha256"
	"fmt"
	"strings"

	"google.golang.org/protobuf/proto"

	commonv1 "github.com/ugurkorkmaz/tranche/gen/go/tranche/common/v1"
	policyv1 "github.com/ugurkorkmaz/tranche/gen/go/tranche/policy/v1"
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
	policyKey := strings.TrimSpace(input.PolicyKey)
	if policyKey == "" || input.PolicyVersion <= 0 {
		return AcceleratedPlanResult{}, fmt.Errorf("%w: policy_key and positive policy version are required", ErrInvalidInput)
	}
	inputSchemaVersion := strings.TrimSpace(input.InputSchemaVersion)
	if inputSchemaVersion == "" {
		inputSchemaVersion = policy.ContextSchemaVersion
	}
	if inputSchemaVersion != policy.ContextSchemaVersion {
		return AcceleratedPlanResult{}, fmt.Errorf(
			"%w: input_schema_version %q is not supported", ErrInvalidInput, inputSchemaVersion,
		)
	}
	if input.AvailablePoolCash < 0 {
		return AcceleratedPlanResult{}, fmt.Errorf("%w: available pool cash must not be negative", ErrInvalidInput)
	}

	liquidityDigest, err := optionalProtoDigest(input.Liquidity)
	if err != nil {
		return AcceleratedPlanResult{}, err
	}
	clockDigest, err := optionalProtoDigest(input.Clock)
	if err != nil {
		return AcceleratedPlanResult{}, err
	}
	claim, err := claimCommand(ctx, ledgerTx, ScopePlanAccelerated, key, struct {
		QuotaID            string `json:"quota_id"`
		Period             int32  `json:"period"`
		PolicyKey          string `json:"policy_key"`
		PolicyVersion      int32  `json:"policy_version"`
		InputSchemaVersion string `json:"input_schema_version"`
		AvailablePoolCash  int64  `json:"available_pool_cash"`
		LiquidityDigest    []byte `json:"liquidity_digest,omitempty"`
		ClockDigest        []byte `json:"clock_digest,omitempty"`
	}{
		QuotaID:            quotaID,
		Period:             input.Period,
		PolicyKey:          policyKey,
		PolicyVersion:      input.PolicyVersion,
		InputSchemaVersion: inputSchemaVersion,
		AvailablePoolCash:  input.AvailablePoolCash,
		LiquidityDigest:    liquidityDigest,
		ClockDigest:        clockDigest,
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

	quota, err := loadQuota(ctx, poolTx, quotaID, false)
	if err != nil {
		return AcceleratedPlanResult{}, err
	}
	if quota.State != QuotaStateActive && quota.State != QuotaStateEligible {
		return AcceleratedPlanResult{}, fmt.Errorf(
			"%w: quota %s is %s and cannot use accelerated delivery",
			ErrInvalidTransition, quota.ID, quota.State,
		)
	}
	parentPool, err := loadPool(ctx, poolTx, quota.PoolID, false)
	if err != nil {
		return AcceleratedPlanResult{}, err
	}
	if parentPool.Status != PoolStatusActive {
		return AcceleratedPlanResult{}, fmt.Errorf("%w: pool %s is %s", ErrPoolNotActive, quota.PoolID, parentPool.Status)
	}

	evalContext := &policyv1.EvalContext{
		Pool: &policyv1.EvalPoolContext{
			PoolId:            parentPool.ID,
			Currency:          &commonv1.CurrencySpec{Currency: parentPool.Currency, Scale: parentPool.Scale},
			DeliveryStrategy:  parentPool.DeliveryStrategy,
			AvailablePoolCash: poolMoney(parentPool.Currency, parentPool.Scale, input.AvailablePoolCash),
		},
		Quota: &policyv1.EvalQuotaContext{
			QuotaId:           quota.ID,
			PoolId:            quota.PoolID,
			ParticipantId:     quota.ParticipantID,
			State:             quota.State,
			TargetAmount:      poolMoney(quota.Currency, quota.Scale, quota.TargetAmount),
			PaidAmount:        poolMoney(quota.Currency, quota.Scale, quota.PaidAmount),
			InstallmentAmount: poolMoney(quota.Currency, quota.Scale, quota.InstallmentAmount),
			InstallmentCount:  quota.InstallmentCount,
			TargetPeriod:      quota.TargetPeriod,
		},
		Liquidity: input.Liquidity,
		Clock:     input.Clock,
	}
	evaluation, err := policy.EvaluatePolicyInCommand(ctx, tx, engine, policy.EvalCommandInput{
		PolicyKey:          policyKey,
		Version:            input.PolicyVersion,
		InputSchemaVersion: inputSchemaVersion,
		Context:            evalContext,
	})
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
		Conditions:    []AllocationCondition{{Code: ReasonCodePolicyApproved, Satisfied: true, Detail: evaluation.TraceID}},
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

func optionalProtoDigest(message proto.Message) ([]byte, error) {
	if message == nil || !message.ProtoReflect().IsValid() {
		return nil, nil
	}
	raw, err := proto.MarshalOptions{Deterministic: true}.Marshal(message)
	if err != nil {
		return nil, fmt.Errorf("%w: encode policy context: %v", ErrInvalidInput, err)
	}
	sum := sha256.Sum256(raw)
	return sum[:], nil
}

func poolMoney(currency string, scale int32, amount int64) *commonv1.Money {
	return &commonv1.Money{Currency: currency, Amount: amount, Scale: scale}
}
