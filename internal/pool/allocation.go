package pool

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"

	"github.com/jackc/pgx/v5"

	policyv1 "github.com/ugurkorkmaz/tranche/internal/contracts/policy/v1"
	"github.com/ugurkorkmaz/tranche/internal/database"
	"github.com/ugurkorkmaz/tranche/internal/policy"
)

// BuildLotteryPlan builds a hold-funded plan for a selected lottery quota.
func BuildLotteryPlan(quota Quota, period int32) (AllocationPlan, error) {
	return buildHoldPlan(quota, period, []AllocationCondition{
		{Code: "LOTTERY_SELECTED", Satisfied: true},
	}, ReasonCodeLotteryDraw)
}

// BuildSequentialPlans orders quotas deterministically by quota number and id
// and builds one hold-funded plan per quota.
func BuildSequentialPlans(quotas []Quota, period int32) ([]AllocationPlan, error) {
	if period <= 0 {
		return nil, fmt.Errorf("%w: period must be positive", ErrInvalidPlan)
	}
	ordered := append([]Quota(nil), quotas...)
	sort.SliceStable(ordered, func(i, j int) bool {
		if ordered[i].QuotaNo == ordered[j].QuotaNo {
			return ordered[i].ID < ordered[j].ID
		}
		return ordered[i].QuotaNo < ordered[j].QuotaNo
	})
	plans := make([]AllocationPlan, 0, len(ordered))
	for i, quota := range ordered {
		plan, err := buildHoldPlan(quota, period, []AllocationCondition{
			{Code: "SEQUENTIAL_ORDER", Satisfied: true, Detail: fmt.Sprintf("position=%d", i+1)},
		}, ReasonCodeSequentialDelivery)
		if err != nil {
			return nil, err
		}
		plans = append(plans, plan)
	}
	return plans, nil
}

// BuildSplitPlans splits a quota target across consecutive periods. One
// allocation is produced per period; any remainder goes to the last slice.
func BuildSplitPlans(quota Quota, startPeriod, sliceCount int32) ([]AllocationPlan, error) {
	if startPeriod <= 0 || sliceCount <= 0 {
		return nil, fmt.Errorf("%w: start period and slice count must be positive", ErrInvalidPlan)
	}
	if quota.TargetAmount <= 0 || int64(sliceCount) > quota.TargetAmount {
		return nil, fmt.Errorf("%w: slice count %d is too large for target amount %d", ErrInvalidPlan, sliceCount, quota.TargetAmount)
	}
	base := quota.TargetAmount / int64(sliceCount)
	remainder := quota.TargetAmount % int64(sliceCount)
	plans := make([]AllocationPlan, 0, sliceCount)
	for i := int32(0); i < sliceCount; i++ {
		amount := base
		if i == sliceCount-1 {
			amount += remainder
		}
		plan, err := buildPlan(quota, startPeriod+i, amount, []AllocationCondition{
			{Code: "SPLIT_SLICE", Satisfied: true, Detail: fmt.Sprintf("slice=%d/%d", i+1, sliceCount)},
		}, ReasonCodeSplitDelivery)
		if err != nil {
			return nil, err
		}
		plans = append(plans, plan)
	}
	return plans, nil
}

func buildHoldPlan(quota Quota, period int32, conditions []AllocationCondition, reasonCode string) (AllocationPlan, error) {
	return buildPlan(quota, period, quota.TargetAmount, conditions, reasonCode)
}

func buildPlan(quota Quota, period int32, amount int64, conditions []AllocationCondition, reasonCode string) (AllocationPlan, error) {
	plan := AllocationPlan{
		QuotaID:       quota.ID,
		Period:        period,
		Currency:      quota.Currency,
		Scale:         quota.Scale,
		Amount:        amount,
		FundingMix:    FundingMix{Hold: amount},
		Conditions:    conditions,
		PolicyVersion: quota.PolicyVersion,
		ReasonCode:    reasonCode,
	}
	return validateAllocationPlan(plan)
}

func validateAllocationPlan(plan AllocationPlan) (AllocationPlan, error) {
	plan.QuotaID = strings.TrimSpace(plan.QuotaID)
	if err := validateUUID("quota_id", plan.QuotaID); err != nil {
		return AllocationPlan{}, fmt.Errorf("%w: %v", ErrInvalidPlan, err)
	}
	if plan.Period <= 0 {
		return AllocationPlan{}, fmt.Errorf("%w: period must be positive", ErrInvalidPlan)
	}
	if err := validateCurrencyScale(plan.Currency, plan.Scale); err != nil {
		return AllocationPlan{}, fmt.Errorf("%w: %v", ErrInvalidPlan, err)
	}
	if plan.Amount <= 0 {
		return AllocationPlan{}, fmt.Errorf("%w: amount must be positive", ErrInvalidPlan)
	}
	total, err := fundingMixTotal(plan.FundingMix)
	if err != nil {
		return AllocationPlan{}, err
	}
	if total != plan.Amount {
		return AllocationPlan{}, fmt.Errorf(
			"%w: funding mix total %d does not equal amount %d", ErrInvalidPlan, total, plan.Amount,
		)
	}
	plan.PolicyVersion = strings.TrimSpace(plan.PolicyVersion)
	plan.ReasonCode = strings.TrimSpace(plan.ReasonCode)
	if plan.Conditions == nil {
		plan.Conditions = make([]AllocationCondition, 0)
	}
	for i := range plan.Conditions {
		plan.Conditions[i].Code = strings.TrimSpace(plan.Conditions[i].Code)
		if plan.Conditions[i].Code == "" {
			return AllocationPlan{}, fmt.Errorf("%w: condition %d code is required", ErrInvalidPlan, i+1)
		}
	}
	return plan, nil
}

func fundingMixTotal(mix FundingMix) (int64, error) {
	values := []int64{mix.Cash, mix.Reserve, mix.Bridge, mix.Slipped, mix.Hold}
	var total int64
	for _, value := range values {
		if value < 0 {
			return 0, fmt.Errorf("%w: funding mix amounts must not be negative", ErrInvalidPlan)
		}
		if value > math.MaxInt64-total {
			return 0, fmt.Errorf("%w: funding mix overflows int64", ErrInvalidPlan)
		}
		total += value
	}
	return total, nil
}

// CreateAllocation evaluates the pool ALLOCATION policy binding, applies the
// collateral gate for accelerated and revised delivery, and persists one
// validated AllocationPlan. The server derives the policy label, reason code,
// approval condition, and trace id from its own evaluation.
func CreateAllocation(
	ctx context.Context,
	tx *database.Tx,
	engine *policy.Engine,
	gate CollateralGate,
	input CreateAllocationInput,
) (Allocation, error) {
	ledgerTx, poolTx, err := poolScopes(tx)
	if err != nil {
		return Allocation{}, err
	}
	if engine == nil {
		return Allocation{}, fmt.Errorf("%w: policy engine is required", ErrInvalidInput)
	}
	key, err := validateIdempotencyKey(input.IdempotencyKey)
	if err != nil {
		return Allocation{}, err
	}
	actor := normalizePolicyActor(input.Actor)
	input.Plan.PolicyVersion = ""
	input.Plan.ReasonCode = ""
	input.Plan.Conditions = nil
	plan, err := validateAllocationPlan(input.Plan)
	if err != nil {
		return Allocation{}, err
	}
	drawEntryID := strings.TrimSpace(input.DrawEntryID)
	if drawEntryID != "" {
		if err := validateUUID("draw_entry_id", drawEntryID); err != nil {
			return Allocation{}, fmt.Errorf("%w: %v", ErrInvalidPlan, err)
		}
	}

	claim, err := claimCommand(ctx, ledgerTx, ScopeCreateAllocation, key, struct {
		QuotaID     string     `json:"quota_id"`
		Period      int32      `json:"period"`
		Amount      int64      `json:"amount"`
		Currency    string     `json:"currency"`
		Scale       int32      `json:"scale"`
		FundingMix  FundingMix `json:"funding_mix"`
		DrawEntryID string     `json:"draw_entry_id,omitempty"`
	}{
		QuotaID:     plan.QuotaID,
		Period:      plan.Period,
		Amount:      plan.Amount,
		Currency:    plan.Currency,
		Scale:       plan.Scale,
		FundingMix:  plan.FundingMix,
		DrawEntryID: drawEntryID,
	})
	if err != nil {
		return Allocation{}, err
	}
	if claim.Replay != nil {
		result, err := replayResult[Allocation](claim)
		if err != nil {
			return Allocation{}, err
		}
		result.Replayed = true
		return result, nil
	}

	poolID, err := poolIDForQuota(ctx, poolTx, plan.QuotaID)
	if err != nil {
		return Allocation{}, err
	}
	parentPool, poolLedger, err := lockPoolForCommand(ctx, poolTx, ledgerTx, poolID)
	if err != nil {
		return Allocation{}, err
	}
	quota, err := loadQuota(ctx, poolTx, plan.QuotaID, true)
	if err != nil {
		return Allocation{}, err
	}
	if parentPool.Status != PoolStatusActive {
		return Allocation{}, fmt.Errorf("%w: pool %s is %s", ErrPoolNotActive, parentPool.ID, parentPool.Status)
	}
	if plan.Period < poolLedger.OpenPeriod {
		return Allocation{}, fmt.Errorf(
			"%w: period %d is closed; pool %s open period is %d",
			ErrInvalidPlan, plan.Period, parentPool.ID, poolLedger.OpenPeriod,
		)
	}
	if quota.State != QuotaStateActive && quota.State != QuotaStateEligible {
		return Allocation{}, fmt.Errorf(
			"%w: quota %s is %s and cannot receive an allocation",
			ErrInvalidTransition, quota.ID, quota.State,
		)
	}
	if plan.Currency != quota.Currency || plan.Scale != quota.Scale {
		return Allocation{}, fmt.Errorf(
			"%w: plan currency/scale %s/%d does not match quota %s/%d",
			ErrInvalidPlan, plan.Currency, plan.Scale, quota.Currency, quota.Scale,
		)
	}
	if plan.Amount > quota.TargetAmount {
		return Allocation{}, fmt.Errorf(
			"%w: plan amount %d exceeds quota target %d", ErrInvalidPlan, plan.Amount, quota.TargetAmount,
		)
	}
	if drawEntryID != "" {
		if err := validateDrawEntry(ctx, poolTx, plan, quota.PoolID, drawEntryID); err != nil {
			return Allocation{}, err
		}
	}
	mutation := &policyv1.EvalMutationContext{
		Operation:      policy.OperationAllocation,
		Period:         plan.Period,
		Amount:         poolMoney(plan.Currency, plan.Scale, plan.Amount),
		FundingCash:    poolMoney(plan.Currency, plan.Scale, plan.FundingMix.Cash),
		FundingReserve: poolMoney(plan.Currency, plan.Scale, plan.FundingMix.Reserve),
		FundingBridge:  poolMoney(plan.Currency, plan.Scale, plan.FundingMix.Bridge),
		FundingSlipped: poolMoney(plan.Currency, plan.Scale, plan.FundingMix.Slipped),
		FundingHold:    poolMoney(plan.Currency, plan.Scale, plan.FundingMix.Hold),
	}
	evaluation, err := evaluateBoundMutation(
		ctx, tx, engine, actor, policy.OperationAllocation, poolLedger.OpenPeriod, parentPool, quota, mutation,
	)
	if err != nil {
		return Allocation{}, err
	}
	if !evaluation.Result {
		return Allocation{}, fmt.Errorf("%w: %s", ErrPolicyRejected, evaluation.PolicyVersion)
	}

	plan.PolicyVersion = evaluation.PolicyVersion
	plan.ReasonCode = allocationReasonCode(quota.DeliveryStrategy)
	plan.Conditions = allocationConditions(quota.DeliveryStrategy, evaluation.TraceID)

	if quota.DeliveryStrategy == DeliveryStrategyAccelerated ||
		quota.DeliveryStrategy == DeliveryStrategyRevised {
		if gate == nil {
			return Allocation{}, fmt.Errorf("%w: collateral gate is required", ErrInvalidInput)
		}
		if err := gate.VerifyDeliveryCollateral(ctx, tx, DeliveryCollateralCheckInput{
			Pool:   parentPool,
			Quota:  quota,
			Period: plan.Period,
			Amount: plan.Amount,
		}); err != nil {
			return Allocation{}, fmt.Errorf("%w: %w", ErrCollateralNotVerified, err)
		}
	}

	allocation, err := insertAllocationRow(ctx, poolTx, plan, quota.PoolID, drawEntryID)
	if err != nil {
		return Allocation{}, err
	}
	allocation.EvaluationTraceID = evaluation.TraceID
	if err := completeCommand(ctx, ledgerTx, ScopeCreateAllocation, key, statusCreated, allocation); err != nil {
		return Allocation{}, err
	}
	return allocation, nil
}

func allocationReasonCode(strategy string) string {
	switch strategy {
	case DeliveryStrategyLottery:
		return ReasonCodeLotteryDraw
	case DeliveryStrategySplit:
		return ReasonCodeSplitDelivery
	case DeliveryStrategyAccelerated:
		return ReasonCodeAcceleratedDelivery
	case DeliveryStrategyRevised:
		return ReasonCodeRevision
	default:
		return ReasonCodeSequentialDelivery
	}
}

func allocationConditions(strategy, traceID string) []AllocationCondition {
	conditions := make([]AllocationCondition, 0, 2)
	switch strategy {
	case DeliveryStrategyLottery:
		conditions = append(conditions, AllocationCondition{Code: "LOTTERY_SELECTED", Satisfied: true})
	case DeliveryStrategySequential:
		conditions = append(conditions, AllocationCondition{Code: "SEQUENTIAL_ORDER", Satisfied: true})
	case DeliveryStrategySplit:
		conditions = append(conditions, AllocationCondition{Code: "SPLIT_SLICE", Satisfied: true})
	}
	conditions = append(conditions, AllocationCondition{
		Code:      ReasonCodePolicyApproved,
		Satisfied: true,
		Detail:    traceID,
	})
	return conditions
}

func normalizePolicyActor(actor policy.Actor) policy.Actor {
	if strings.TrimSpace(actor.Subject) == "" {
		actor.Subject = "system"
	}
	return actor
}

// GetAllocation loads one allocation by id.
func GetAllocation(ctx context.Context, tx *database.Tx, allocationID string) (Allocation, error) {
	if tx == nil {
		return Allocation{}, fmt.Errorf("%w: transaction is nil", ErrInvalidInput)
	}
	poolTx, err := tx.Scoped(database.Pool)
	if err != nil {
		return Allocation{}, err
	}
	allocationID = strings.TrimSpace(allocationID)
	if err := validateUUID("allocation_id", allocationID); err != nil {
		return Allocation{}, err
	}
	return loadAllocation(ctx, poolTx, allocationID)
}

func insertAllocationRow(ctx context.Context, poolTx *database.ModuleTx, plan AllocationPlan, poolID, drawEntryID string) (Allocation, error) {
	conditionsJSON, err := json.Marshal(plan.Conditions)
	if err != nil {
		return Allocation{}, fmt.Errorf("%w: encode conditions: %v", ErrInvalidPlan, err)
	}
	var drawEntryArg any
	if strings.TrimSpace(drawEntryID) != "" {
		drawEntryArg = drawEntryID
	}
	allocation := Allocation{
		QuotaID:     plan.QuotaID,
		PoolID:      poolID,
		Plan:        plan,
		DrawEntryID: strings.TrimSpace(drawEntryID),
	}
	err = poolTx.QueryRow(ctx, `
		INSERT INTO allocations (
			quota_id, pool_id, period, amount,
			cash_amount, reserve_amount, bridge_amount, slipped_amount, hold_amount,
			currency, amount_scale, state, policy_version, reason_code,
			draw_entry_id, conditions
		)
		VALUES (
			$1::uuid, $2::uuid, $3, $4,
			$5, $6, $7, $8, $9,
			$10, $11, 'DRAFT', $12, $13,
			$14::uuid, $15::jsonb
		)
		RETURNING id::text, state, COALESCE(draw_entry_id::text, ''), created_at, updated_at`,
		plan.QuotaID,
		poolID,
		plan.Period,
		plan.Amount,
		plan.FundingMix.Cash,
		plan.FundingMix.Reserve,
		plan.FundingMix.Bridge,
		plan.FundingMix.Slipped,
		plan.FundingMix.Hold,
		plan.Currency,
		plan.Scale,
		plan.PolicyVersion,
		plan.ReasonCode,
		drawEntryArg,
		conditionsJSON,
	).Scan(
		&allocation.ID,
		&allocation.State,
		&allocation.DrawEntryID,
		&allocation.CreatedAt,
		&allocation.UpdatedAt,
	)
	if err != nil {
		if isUniqueViolation(err) {
			return Allocation{}, fmt.Errorf(
				"%w: %s period %d", ErrAllocationExists, plan.QuotaID, plan.Period,
			)
		}
		return Allocation{}, fmt.Errorf("pool: insert allocation: %w", err)
	}
	allocation.Plan.Conditions = plan.Conditions
	return allocation, nil
}

func validateDrawEntry(ctx context.Context, poolTx *database.ModuleTx, plan AllocationPlan, poolID, drawEntryID string) error {
	var (
		entryPoolID  string
		entryQuotaID string
		selected     bool
		drawPeriod   int32
	)
	err := poolTx.QueryRow(ctx, `
		SELECT de.pool_id::text, de.quota_id::text, de.selected, d.period
		FROM draw_entries de
		JOIN draws d ON d.id = de.draw_id
		WHERE de.id = $1::uuid`, drawEntryID).Scan(
		&entryPoolID, &entryQuotaID, &selected, &drawPeriod,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("%w: %s", ErrInvalidDrawEntry, drawEntryID)
		}
		return fmt.Errorf("pool: load draw entry: %w", err)
	}
	if entryPoolID != poolID || entryQuotaID != plan.QuotaID ||
		!selected || drawPeriod != plan.Period {
		return fmt.Errorf("%w: %s", ErrInvalidDrawEntry, drawEntryID)
	}
	return nil
}

func loadAllocation(ctx context.Context, poolTx *database.ModuleTx, allocationID string) (Allocation, error) {
	allocation, err := scanAllocation(poolTx.QueryRow(ctx, `
		SELECT `+allocationColumns+`
		FROM allocations
		WHERE id = $1::uuid`, allocationID))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Allocation{}, fmt.Errorf("%w: %s", ErrAllocationNotFound, allocationID)
		}
		return Allocation{}, fmt.Errorf("pool: load allocation: %w", err)
	}
	return allocation, nil
}

func scanAllocation(row pgx.Row) (Allocation, error) {
	var (
		allocation      Allocation
		conditionsBytes []byte
	)
	err := row.Scan(
		&allocation.ID,
		&allocation.QuotaID,
		&allocation.PoolID,
		&allocation.Plan.Period,
		&allocation.Plan.Amount,
		&allocation.Plan.FundingMix.Cash,
		&allocation.Plan.FundingMix.Reserve,
		&allocation.Plan.FundingMix.Bridge,
		&allocation.Plan.FundingMix.Slipped,
		&allocation.Plan.FundingMix.Hold,
		&allocation.Plan.Currency,
		&allocation.Plan.Scale,
		&allocation.State,
		&allocation.Plan.PolicyVersion,
		&allocation.Plan.ReasonCode,
		&allocation.DrawEntryID,
		&conditionsBytes,
		&allocation.CreatedAt,
		&allocation.UpdatedAt,
	)
	if err != nil {
		return Allocation{}, err
	}
	allocation.Plan.QuotaID = allocation.QuotaID
	if err := json.Unmarshal(conditionsBytes, &allocation.Plan.Conditions); err != nil {
		return Allocation{}, fmt.Errorf("pool: decode allocation conditions: %w", err)
	}
	if allocation.Plan.Conditions == nil {
		allocation.Plan.Conditions = make([]AllocationCondition, 0)
	}
	return allocation, nil
}
