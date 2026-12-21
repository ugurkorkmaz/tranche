package pool

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/ugurkorkmaz/tranche/internal/database"
)

const allocationColumns = `
	id::text, quota_id::text, pool_id::text, period, amount::bigint,
	cash_amount::bigint, reserve_amount::bigint, bridge_amount::bigint,
	slipped_amount::bigint, hold_amount::bigint,
	currency, amount_scale, state, policy_version, reason_code,
	COALESCE(draw_entry_id::text, ''), conditions, created_at, updated_at`

// UpdateAllocationInput applies a waterfall funding decision to one allocation.
// The caller owns idempotency and transaction boundaries.
type UpdateAllocationInput struct {
	AllocationID  string
	FundingMix    FundingMix
	State         string
	ReasonCode    string
	PolicyVersion string
	Conditions    []AllocationCondition
}

// ListPeriodAllocations returns all allocations for a pool and period ordered
// deterministically by creation time and id.
func ListPeriodAllocations(ctx context.Context, tx *database.Tx, poolID string, period int32) ([]Allocation, error) {
	poolTx, err := poolReadScope(tx)
	if err != nil {
		return nil, err
	}
	poolID = strings.TrimSpace(poolID)
	if err := validateUUID("pool_id", poolID); err != nil {
		return nil, err
	}
	if period <= 0 {
		return nil, fmt.Errorf("%w: period must be positive", ErrInvalidInput)
	}
	return queryAllocations(ctx, poolTx, `
		SELECT `+allocationColumns+`
		FROM allocations
		WHERE pool_id = $1::uuid AND period = $2
		ORDER BY created_at, id`, poolID, period)
}

// ListOnHoldAllocations returns ON_HOLD allocations for a pool from earlier
// periods ordered by period, creation time, and id.
func ListOnHoldAllocations(ctx context.Context, tx *database.Tx, poolID string, beforePeriod int32) ([]Allocation, error) {
	poolTx, err := poolReadScope(tx)
	if err != nil {
		return nil, err
	}
	poolID = strings.TrimSpace(poolID)
	if err := validateUUID("pool_id", poolID); err != nil {
		return nil, err
	}
	if beforePeriod <= 0 {
		return nil, fmt.Errorf("%w: before_period must be positive", ErrInvalidInput)
	}
	return queryAllocations(ctx, poolTx, `
		SELECT `+allocationColumns+`
		FROM allocations
		WHERE pool_id = $1::uuid
		  AND period < $2
		  AND state = 'ON_HOLD'
		ORDER BY period, created_at, id`, poolID, beforePeriod)
}

func queryAllocations(ctx context.Context, poolTx *database.ModuleTx, query string, args ...any) ([]Allocation, error) {
	rows, err := poolTx.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("pool: list allocations: %w", err)
	}
	defer rows.Close()
	allocations := make([]Allocation, 0)
	for rows.Next() {
		allocation, err := scanAllocation(rows)
		if err != nil {
			return nil, fmt.Errorf("pool: scan allocation: %w", err)
		}
		allocations = append(allocations, allocation)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("pool: iterate allocations: %w", err)
	}
	return allocations, nil
}

// UpdateAllocation stores a waterfall funding decision. The funding mix must
// still sum to the allocation amount and the state change must be allowed by
// the allocation state machine.
func UpdateAllocation(ctx context.Context, tx *database.Tx, input UpdateAllocationInput) (Allocation, error) {
	poolTx, err := poolWriteScope(tx)
	if err != nil {
		return Allocation{}, err
	}
	allocationID := strings.TrimSpace(input.AllocationID)
	if err := validateUUID("allocation_id", allocationID); err != nil {
		return Allocation{}, err
	}
	reasonCode := strings.TrimSpace(input.ReasonCode)
	if reasonCode == "" {
		return Allocation{}, fmt.Errorf("%w: reason_code is required", ErrInvalidPlan)
	}
	policyVersion := strings.TrimSpace(input.PolicyVersion)
	if policyVersion == "" {
		return Allocation{}, fmt.Errorf("%w: policy_version is required", ErrInvalidPlan)
	}
	conditions := input.Conditions
	if conditions == nil {
		conditions = make([]AllocationCondition, 0)
	}
	for i := range conditions {
		conditions[i].Code = strings.TrimSpace(conditions[i].Code)
		if conditions[i].Code == "" {
			return Allocation{}, fmt.Errorf("%w: condition %d code is required", ErrInvalidPlan, i+1)
		}
	}

	existing, err := scanAllocation(poolTx.QueryRow(ctx, `
		SELECT `+allocationColumns+`
		FROM allocations
		WHERE id = $1::uuid
		FOR UPDATE`, allocationID))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Allocation{}, fmt.Errorf("%w: %s", ErrAllocationNotFound, allocationID)
		}
		return Allocation{}, fmt.Errorf("pool: load allocation for update: %w", err)
	}
	if !CanTransitionAllocationState(existing.State, input.State) {
		return Allocation{}, fmt.Errorf(
			"%w: allocation %s cannot move from %s to %s",
			ErrInvalidTransition, existing.ID, existing.State, input.State,
		)
	}
	total, err := fundingMixTotal(input.FundingMix)
	if err != nil {
		return Allocation{}, err
	}
	if total != existing.Plan.Amount {
		return Allocation{}, fmt.Errorf(
			"%w: funding mix total %d does not equal amount %d",
			ErrInvalidPlan, total, existing.Plan.Amount,
		)
	}
	conditionsJSON, err := json.Marshal(conditions)
	if err != nil {
		return Allocation{}, fmt.Errorf("%w: encode conditions: %v", ErrInvalidPlan, err)
	}

	tag, err := poolTx.Exec(ctx, `
		UPDATE allocations
		SET cash_amount = $2,
		    reserve_amount = $3,
		    bridge_amount = $4,
		    slipped_amount = $5,
		    hold_amount = $6,
		    state = $7,
		    reason_code = $8,
		    policy_version = $9,
		    conditions = $10::jsonb,
		    updated_at = now()
		WHERE id = $1::uuid`,
		allocationID,
		input.FundingMix.Cash,
		input.FundingMix.Reserve,
		input.FundingMix.Bridge,
		input.FundingMix.Slipped,
		input.FundingMix.Hold,
		input.State,
		reasonCode,
		policyVersion,
		conditionsJSON,
	)
	if err != nil {
		return Allocation{}, fmt.Errorf("pool: update allocation waterfall: %w", err)
	}
	if tag.RowsAffected() != 1 {
		return Allocation{}, fmt.Errorf("%w: %s", ErrAllocationNotFound, allocationID)
	}
	return loadAllocation(ctx, poolTx, allocationID)
}

// RescheduleQuotaPeriod moves a quota target period forward and records the
// RESCHEDULED side state when the quota state machine allows it. The caller
// owns idempotency and transaction boundaries.
func RescheduleQuotaPeriod(ctx context.Context, tx *database.Tx, quotaID string, toPeriod int32) (Quota, error) {
	poolTx, err := poolWriteScope(tx)
	if err != nil {
		return Quota{}, err
	}
	quotaID = strings.TrimSpace(quotaID)
	if err := validateUUID("quota_id", quotaID); err != nil {
		return Quota{}, err
	}
	if toPeriod <= 0 {
		return Quota{}, fmt.Errorf("%w: to_period must be positive", ErrInvalidInput)
	}
	quota, err := loadQuota(ctx, poolTx, quotaID, true)
	if err != nil {
		return Quota{}, err
	}
	newState := quota.State
	if CanTransitionQuotaState(quota.State, QuotaStateRescheduled) {
		newState = QuotaStateRescheduled
	}
	updated, err := loadQuotaRow(ctx, poolTx, `
		UPDATE quotas
		SET target_period = $2, state = $3, updated_at = now()
		WHERE id = $1::uuid
		RETURNING `+quotaColumns, quota.ID, toPeriod, newState)
	if err != nil {
		return Quota{}, fmt.Errorf("pool: reschedule quota period: %w", err)
	}
	return updated, nil
}

func poolReadScope(tx *database.Tx) (*database.ModuleTx, error) {
	if tx == nil {
		return nil, fmt.Errorf("%w: transaction is nil", ErrInvalidInput)
	}
	poolTx, err := tx.Scoped(database.Pool)
	if err != nil {
		return nil, err
	}
	return poolTx, nil
}

func poolWriteScope(tx *database.Tx) (*database.ModuleTx, error) {
	return poolReadScope(tx)
}
