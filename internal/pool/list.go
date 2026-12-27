package pool

import (
	"context"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/ugurkorkmaz/tranche/internal/database"
)

// ListPoolsInput filters the pool list. Empty fields match every value.
type ListPoolsInput struct {
	Status string
}

// ListQuotasInput filters the quota list. Empty fields match every value.
type ListQuotasInput struct {
	PoolID        string
	ParticipantID string
	State         string
}

// ListAllocationsInput filters the allocation list. Empty fields match every value.
type ListAllocationsInput struct {
	PoolID  string
	QuotaID string
}

// ListPools returns pools ordered by creation time descending, then id.
func ListPools(ctx context.Context, tx *database.Tx, input ListPoolsInput) ([]Pool, error) {
	poolTx, err := poolReadScope(tx)
	if err != nil {
		return nil, err
	}
	query := `SELECT ` + poolColumns + ` FROM pools`
	args := make([]any, 0, 1)
	if status := strings.TrimSpace(input.Status); status != "" {
		switch status {
		case PoolStatusDraft, PoolStatusActive, PoolStatusClosed:
		default:
			return nil, fmt.Errorf("%w: unknown pool status %q", ErrInvalidInput, status)
		}
		args = append(args, status)
		query += ` WHERE status = $1`
	}
	query += ` ORDER BY created_at DESC, id`
	rows, err := poolTx.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("pool: list pools: %w", err)
	}
	defer rows.Close()
	pools := make([]Pool, 0)
	for rows.Next() {
		var item Pool
		if err := scanPool(rows, &item); err != nil {
			return nil, fmt.Errorf("pool: scan pool: %w", err)
		}
		pools = append(pools, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("pool: iterate pools: %w", err)
	}
	return pools, nil
}

// ListQuotas returns quotas ordered by creation time descending, then id.
func ListQuotas(ctx context.Context, tx *database.Tx, input ListQuotasInput) ([]Quota, error) {
	poolTx, err := poolReadScope(tx)
	if err != nil {
		return nil, err
	}
	conditions := make([]string, 0, 3)
	args := make([]any, 0, 3)
	addCondition := func(column, value string) {
		args = append(args, value)
		conditions = append(conditions, fmt.Sprintf("%s = $%d", column, len(args)))
	}
	if poolID := strings.TrimSpace(input.PoolID); poolID != "" {
		if err := validateUUID("pool_id", poolID); err != nil {
			return nil, err
		}
		addCondition("pool_id", poolID)
	}
	if participantID := strings.TrimSpace(input.ParticipantID); participantID != "" {
		if err := validateUUID("participant_id", participantID); err != nil {
			return nil, err
		}
		addCondition("participant_id", participantID)
	}
	if state := strings.TrimSpace(input.State); state != "" {
		if !isValidQuotaState(state) {
			return nil, fmt.Errorf("%w: unknown quota state %q", ErrInvalidInput, state)
		}
		addCondition("state", state)
	}
	query := `SELECT ` + quotaColumns + ` FROM quotas`
	if len(conditions) > 0 {
		query += ` WHERE ` + strings.Join(conditions, " AND ")
	}
	query += ` ORDER BY created_at DESC, id`
	rows, err := poolTx.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("pool: list quotas: %w", err)
	}
	defer rows.Close()
	quotas := make([]Quota, 0)
	for rows.Next() {
		item, err := scanQuotaRow(rows)
		if err != nil {
			return nil, fmt.Errorf("pool: scan quota: %w", err)
		}
		quotas = append(quotas, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("pool: iterate quotas: %w", err)
	}
	return quotas, nil
}

// ListAllocations returns allocations ordered by period descending, creation
// time, and id.
func ListAllocations(ctx context.Context, tx *database.Tx, input ListAllocationsInput) ([]Allocation, error) {
	poolTx, err := poolReadScope(tx)
	if err != nil {
		return nil, err
	}
	conditions := make([]string, 0, 2)
	args := make([]any, 0, 2)
	addCondition := func(column, value string) {
		args = append(args, value)
		conditions = append(conditions, fmt.Sprintf("%s = $%d", column, len(args)))
	}
	if poolID := strings.TrimSpace(input.PoolID); poolID != "" {
		if err := validateUUID("pool_id", poolID); err != nil {
			return nil, err
		}
		addCondition("pool_id", poolID)
	}
	if quotaID := strings.TrimSpace(input.QuotaID); quotaID != "" {
		if err := validateUUID("quota_id", quotaID); err != nil {
			return nil, err
		}
		addCondition("quota_id", quotaID)
	}
	query := `SELECT ` + allocationColumns + ` FROM allocations`
	if len(conditions) > 0 {
		query += ` WHERE ` + strings.Join(conditions, " AND ")
	}
	query += ` ORDER BY period DESC, created_at, id`
	rows, err := poolTx.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("pool: list allocations: %w", err)
	}
	defer rows.Close()
	allocations := make([]Allocation, 0)
	for rows.Next() {
		item, err := scanAllocation(rows)
		if err != nil {
			return nil, fmt.Errorf("pool: scan allocation: %w", err)
		}
		allocations = append(allocations, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("pool: iterate allocations: %w", err)
	}
	return allocations, nil
}

func scanQuotaRow(row pgx.Row) (Quota, error) {
	var quota Quota
	err := row.Scan(
		&quota.ID,
		&quota.PoolID,
		&quota.QuotaNo,
		&quota.ParticipantID,
		&quota.State,
		&quota.TargetAmount,
		&quota.PaidAmount,
		&quota.InstallmentAmount,
		&quota.Currency,
		&quota.Scale,
		&quota.InstallmentCount,
		&quota.TargetPeriod,
		&quota.DeliveryStrategy,
		&quota.BranchID,
		&quota.PolicyVersion,
		&quota.ParticipationFeeFixed,
		&quota.ParticipationFeeBps,
		&quota.ParticipationFeeTotal,
		&quota.FeePaidAmount,
		&quota.CreatedAt,
		&quota.UpdatedAt,
	)
	if err != nil {
		return Quota{}, err
	}
	return quota, nil
}
