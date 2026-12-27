package pool

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/ugurkorkmaz/tranche/internal/database"
	"github.com/ugurkorkmaz/tranche/internal/ledger"
)

const statusOK = 200

const poolColumns = `
	id::text, code, name, currency, amount_scale, delivery_strategy, status,
	COALESCE(branch_id::text, ''), policy_version,
	COALESCE(starts_on::text, ''), COALESCE(ends_on::text, ''),
	created_at, updated_at`

const quotaColumns = `
	id::text, pool_id::text, quota_no, participant_id::text, state,
	target_amount::bigint, paid_amount::bigint, installment_amount::bigint,
	currency, amount_scale, installment_count, target_period,
	delivery_strategy, COALESCE(branch_id::text, ''), policy_version,
	participation_fee_fixed::bigint, participation_fee_bps,
	participation_fee_total::bigint, fee_paid_amount::bigint,
	created_at, updated_at`

// CreatePool creates a draft pool using caller-owned idempotency.
func CreatePool(ctx context.Context, tx *database.Tx, input CreatePoolInput) (Pool, error) {
	ledgerTx, poolTx, err := poolScopes(tx)
	if err != nil {
		return Pool{}, err
	}
	key, err := validateIdempotencyKey(input.IdempotencyKey)
	if err != nil {
		return Pool{}, err
	}

	code := strings.TrimSpace(input.Code)
	name := strings.TrimSpace(input.Name)
	currency := strings.TrimSpace(input.Currency)
	strategy := strings.TrimSpace(input.DeliveryStrategy)
	branchID := strings.TrimSpace(input.BranchID)
	policyVersion := strings.TrimSpace(input.PolicyVersion)
	startsOn, err := parseOptionalDate("starts_on", input.StartsOn)
	if err != nil {
		return Pool{}, err
	}
	endsOn, err := parseOptionalDate("ends_on", input.EndsOn)
	if err != nil {
		return Pool{}, err
	}
	if code == "" || name == "" {
		return Pool{}, fmt.Errorf("%w: code and name are required", ErrInvalidInput)
	}
	if err := validateCurrencyScale(currency, input.Scale); err != nil {
		return Pool{}, err
	}
	if err := validateStrategy(strategy); err != nil {
		return Pool{}, err
	}
	if branchID != "" {
		if err := validateUUID("branch_id", branchID); err != nil {
			return Pool{}, err
		}
	}
	if policyVersion == "" {
		return Pool{}, fmt.Errorf("%w: policy_version is required", ErrInvalidInput)
	}
	if startsOn != "" && endsOn != "" && endsOn < startsOn {
		return Pool{}, fmt.Errorf("%w: ends_on must not be before starts_on", ErrInvalidInput)
	}

	claim, err := claimCommand(ctx, ledgerTx, ScopeCreatePool, key, struct {
		Code             string `json:"code"`
		Name             string `json:"name"`
		Currency         string `json:"currency"`
		Scale            int32  `json:"scale"`
		DeliveryStrategy string `json:"delivery_strategy"`
		BranchID         string `json:"branch_id,omitempty"`
		PolicyVersion    string `json:"policy_version"`
		StartsOn         string `json:"starts_on,omitempty"`
		EndsOn           string `json:"ends_on,omitempty"`
	}{
		Code:             code,
		Name:             name,
		Currency:         currency,
		Scale:            input.Scale,
		DeliveryStrategy: strategy,
		BranchID:         branchID,
		PolicyVersion:    policyVersion,
		StartsOn:         startsOn,
		EndsOn:           endsOn,
	})
	if err != nil {
		return Pool{}, err
	}
	if claim.Replay != nil {
		result, err := replayResult[Pool](claim)
		if err != nil {
			return Pool{}, err
		}
		result.Replayed = true
		return result, nil
	}

	result := Pool{
		Code:             code,
		Name:             name,
		Currency:         currency,
		Scale:            input.Scale,
		DeliveryStrategy: strategy,
		Status:           PoolStatusDraft,
		BranchID:         branchID,
		PolicyVersion:    policyVersion,
		StartsOn:         startsOn,
		EndsOn:           endsOn,
	}
	row := poolTx.QueryRow(ctx, `
		INSERT INTO pools (
			code, name, currency, amount_scale, delivery_strategy,
			branch_id, policy_version, starts_on, ends_on
		)
		VALUES ($1, $2, $3, $4, $5, NULLIF($6, '')::uuid, $7, NULLIF($8, '')::date, NULLIF($9, '')::date)
		RETURNING `+poolColumns,
		result.Code,
		result.Name,
		result.Currency,
		result.Scale,
		result.DeliveryStrategy,
		result.BranchID,
		result.PolicyVersion,
		result.StartsOn,
		result.EndsOn,
	)
	if err := scanPool(row, &result); err != nil {
		if isUniqueViolation(err) {
			return Pool{}, fmt.Errorf("%w: %s", ErrPoolExists, code)
		}
		return Pool{}, fmt.Errorf("pool: insert pool: %w", err)
	}
	if err := ledger.InsertPoolLedger(ctx, ledgerTx, result.ID, result.Currency, result.Scale); err != nil {
		return Pool{}, err
	}
	if err := completeCommand(ctx, ledgerTx, ScopeCreatePool, key, statusCreated, result); err != nil {
		return Pool{}, err
	}
	return result, nil
}

// ActivatePool moves a draft pool to active status.
func ActivatePool(ctx context.Context, tx *database.Tx, input PoolActionInput) (Pool, error) {
	return changePoolStatus(ctx, tx, input, ScopeActivatePool, PoolStatusActive)
}

// ClosePool moves an active pool to closed status.
func ClosePool(ctx context.Context, tx *database.Tx, input PoolActionInput) (Pool, error) {
	return changePoolStatus(ctx, tx, input, ScopeClosePool, PoolStatusClosed)
}

func changePoolStatus(ctx context.Context, tx *database.Tx, input PoolActionInput, scope, targetStatus string) (Pool, error) {
	ledgerTx, poolTx, err := poolScopes(tx)
	if err != nil {
		return Pool{}, err
	}
	key, err := validateIdempotencyKey(input.IdempotencyKey)
	if err != nil {
		return Pool{}, err
	}
	poolID := strings.TrimSpace(input.PoolID)
	if err := validateUUID("pool_id", poolID); err != nil {
		return Pool{}, err
	}

	claim, err := claimCommand(ctx, ledgerTx, scope, key, struct {
		PoolID string `json:"pool_id"`
	}{PoolID: poolID})
	if err != nil {
		return Pool{}, err
	}
	if claim.Replay != nil {
		result, err := replayResult[Pool](claim)
		if err != nil {
			return Pool{}, err
		}
		result.Replayed = true
		return result, nil
	}

	current, err := loadPool(ctx, poolTx, poolID, true)
	if err != nil {
		return Pool{}, err
	}
	if !CanTransitionPoolStatus(current.Status, targetStatus) {
		return Pool{}, fmt.Errorf(
			"%w: pool %s cannot move from %s to %s",
			ErrInvalidTransition, poolID, current.Status, targetStatus,
		)
	}

	result, err := scanPoolRow(poolTx.QueryRow(ctx, `
		UPDATE pools
		SET status = $2, updated_at = now()
		WHERE id = $1::uuid
		RETURNING `+poolColumns, poolID, targetStatus))
	if err != nil {
		return Pool{}, fmt.Errorf("pool: update pool status: %w", err)
	}
	if err := completeCommand(ctx, ledgerTx, scope, key, statusOK, result); err != nil {
		return Pool{}, err
	}
	return result, nil
}

// LockPool locks a pool row for a coordinator transaction command and returns
// the stored header. Callers use it first to keep the pool -> quota/exit ->
// reserve/tranche -> allocation lock order.
func LockPool(ctx context.Context, tx *database.Tx, poolID string) (Pool, error) {
	if tx == nil {
		return Pool{}, fmt.Errorf("%w: transaction is nil", ErrInvalidInput)
	}
	poolTx, err := tx.Scoped(database.Pool)
	if err != nil {
		return Pool{}, err
	}
	poolID = strings.TrimSpace(poolID)
	if err := validateUUID("pool_id", poolID); err != nil {
		return Pool{}, err
	}
	return loadPool(ctx, poolTx, poolID, true)
}

func lockPoolForCommand(
	ctx context.Context,
	poolTx, ledgerTx *database.ModuleTx,
	poolID string,
) (Pool, ledger.PoolLedger, error) {
	parentPool, err := loadPool(ctx, poolTx, poolID, true)
	if err != nil {
		return Pool{}, ledger.PoolLedger{}, err
	}
	poolLedger, err := ledger.LockPoolLedger(ctx, ledgerTx, poolID)
	if err != nil {
		return Pool{}, ledger.PoolLedger{}, err
	}
	return parentPool, poolLedger, nil
}

func poolIDForQuota(ctx context.Context, poolTx *database.ModuleTx, quotaID string) (string, error) {
	var poolID string
	err := poolTx.QueryRow(ctx, `
		SELECT pool_id::text FROM quotas WHERE id = $1::uuid`, quotaID).Scan(&poolID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return "", fmt.Errorf("%w", ErrQuotaNotFound)
		}
		return "", fmt.Errorf("pool: load quota pool: %w", err)
	}
	return poolID, nil
}

// GetPool loads one pool by id.
func GetPool(ctx context.Context, tx *database.Tx, poolID string) (Pool, error) {
	if tx == nil {
		return Pool{}, fmt.Errorf("%w: transaction is nil", ErrInvalidInput)
	}
	poolTx, err := tx.Scoped(database.Pool)
	if err != nil {
		return Pool{}, err
	}
	poolID = strings.TrimSpace(poolID)
	if err := validateUUID("pool_id", poolID); err != nil {
		return Pool{}, err
	}
	return loadPool(ctx, poolTx, poolID, false)
}

// CreateQuota creates a pending quota and generates its installment schedules.
func CreateQuota(ctx context.Context, tx *database.Tx, input CreateQuotaInput) (Quota, error) {
	ledgerTx, poolTx, err := poolScopes(tx)
	if err != nil {
		return Quota{}, err
	}
	key, err := validateIdempotencyKey(input.IdempotencyKey)
	if err != nil {
		return Quota{}, err
	}

	poolID := strings.TrimSpace(input.PoolID)
	quotaNo := strings.TrimSpace(input.QuotaNo)
	participantID := strings.TrimSpace(input.ParticipantID)
	strategy := strings.TrimSpace(input.DeliveryStrategy)
	branchID := strings.TrimSpace(input.BranchID)
	policyVersion := strings.TrimSpace(input.PolicyVersion)
	if err := validateUUID("pool_id", poolID); err != nil {
		return Quota{}, err
	}
	if quotaNo == "" {
		return Quota{}, fmt.Errorf("%w: quota_no is required", ErrInvalidInput)
	}
	if err := validateUUID("participant_id", participantID); err != nil {
		return Quota{}, err
	}
	if err := validateQuotaAmounts(input); err != nil {
		return Quota{}, err
	}
	if strategy != "" {
		if err := validateStrategy(strategy); err != nil {
			return Quota{}, err
		}
	}
	if branchID != "" {
		if err := validateUUID("branch_id", branchID); err != nil {
			return Quota{}, err
		}
	}
	totalFee, err := CalculateParticipationFee(
		input.TargetAmount, input.ParticipationFeeFixed, input.ParticipationFeeBps,
	)
	if err != nil {
		return Quota{}, fmt.Errorf("%w: %v", ErrInvalidInput, err)
	}
	feeShares, err := DistributeParticipationFee(totalFee, input.InstallmentCount)
	if err != nil {
		return Quota{}, fmt.Errorf("%w: %v", ErrInvalidInput, err)
	}

	claim, err := claimCommand(ctx, ledgerTx, ScopeCreateQuota, key, struct {
		PoolID                string `json:"pool_id"`
		QuotaNo               string `json:"quota_no"`
		ParticipantID         string `json:"participant_id"`
		TargetAmount          int64  `json:"target_amount"`
		InstallmentAmount     int64  `json:"installment_amount"`
		InstallmentCount      int32  `json:"installment_count"`
		TargetPeriod          int32  `json:"target_period"`
		DeliveryStrategy      string `json:"delivery_strategy,omitempty"`
		BranchID              string `json:"branch_id,omitempty"`
		PolicyVersion         string `json:"policy_version,omitempty"`
		ParticipationFeeFixed int64  `json:"participation_fee_fixed,omitempty"`
		ParticipationFeeBps   int32  `json:"participation_fee_bps,omitempty"`
	}{
		PoolID:                poolID,
		QuotaNo:               quotaNo,
		ParticipantID:         participantID,
		TargetAmount:          input.TargetAmount,
		InstallmentAmount:     input.InstallmentAmount,
		InstallmentCount:      input.InstallmentCount,
		TargetPeriod:          input.TargetPeriod,
		DeliveryStrategy:      strategy,
		BranchID:              branchID,
		PolicyVersion:         policyVersion,
		ParticipationFeeFixed: input.ParticipationFeeFixed,
		ParticipationFeeBps:   input.ParticipationFeeBps,
	})
	if err != nil {
		return Quota{}, err
	}
	if claim.Replay != nil {
		result, err := replayResult[Quota](claim)
		if err != nil {
			return Quota{}, err
		}
		result.Replayed = true
		return result, nil
	}

	parentPool, err := loadPool(ctx, poolTx, poolID, false)
	if err != nil {
		return Quota{}, err
	}
	if parentPool.Status != PoolStatusActive {
		return Quota{}, fmt.Errorf("%w: pool %s is %s", ErrPoolNotActive, poolID, parentPool.Status)
	}
	if strategy == "" {
		strategy = parentPool.DeliveryStrategy
	}
	if policyVersion == "" {
		policyVersion = parentPool.PolicyVersion
	}
	if branchID == "" {
		branchID = parentPool.BranchID
	}
	if parentPool.StartsOn == "" {
		return Quota{}, fmt.Errorf("%w: pool starts_on is required to generate schedules", ErrInvalidQuotaSchedule)
	}
	dueDates, err := scheduleDueDates(parentPool.StartsOn, input.InstallmentCount)
	if err != nil {
		return Quota{}, fmt.Errorf("%w: parse pool starts_on: %v", ErrInvalidQuotaSchedule, err)
	}

	result := Quota{
		PoolID:                poolID,
		QuotaNo:               quotaNo,
		ParticipantID:         participantID,
		State:                 QuotaStatePending,
		TargetAmount:          input.TargetAmount,
		PaidAmount:            0,
		InstallmentAmount:     input.InstallmentAmount,
		Currency:              parentPool.Currency,
		Scale:                 parentPool.Scale,
		InstallmentCount:      input.InstallmentCount,
		TargetPeriod:          input.TargetPeriod,
		DeliveryStrategy:      strategy,
		BranchID:              branchID,
		PolicyVersion:         policyVersion,
		ParticipationFeeFixed: input.ParticipationFeeFixed,
		ParticipationFeeBps:   input.ParticipationFeeBps,
		ParticipationFeeTotal: totalFee,
		FeePaidAmount:         0,
	}
	row := poolTx.QueryRow(ctx, `
		INSERT INTO quotas (
			pool_id, quota_no, participant_id, state, target_amount,
			paid_amount, installment_amount, installment_count, target_period,
			delivery_strategy, currency, amount_scale, branch_id, policy_version,
			participation_fee_fixed, participation_fee_bps, participation_fee_total, fee_paid_amount
		)
		VALUES (
			$1::uuid, $2, $3::uuid, 'PENDING', $4, 0, $5, $6, $7, $8, $9, $10, NULLIF($11, '')::uuid, $12,
			$13, $14, $15, 0
		)
		RETURNING id::text, state, paid_amount::bigint, created_at, updated_at`,
		result.PoolID,
		result.QuotaNo,
		result.ParticipantID,
		result.TargetAmount,
		result.InstallmentAmount,
		result.InstallmentCount,
		result.TargetPeriod,
		result.DeliveryStrategy,
		result.Currency,
		result.Scale,
		result.BranchID,
		result.PolicyVersion,
		result.ParticipationFeeFixed,
		result.ParticipationFeeBps,
		result.ParticipationFeeTotal,
	)
	if err := row.Scan(&result.ID, &result.State, &result.PaidAmount, &result.CreatedAt, &result.UpdatedAt); err != nil {
		if isUniqueViolation(err) {
			return Quota{}, fmt.Errorf("%w: %s/%s", ErrQuotaExists, poolID, quotaNo)
		}
		return Quota{}, fmt.Errorf("pool: insert quota: %w", err)
	}

	for i, dueOn := range dueDates {
		if _, err := poolTx.Exec(ctx, `
			INSERT INTO schedules (
				quota_id, period_no, due_on, amount, fee_amount, currency, amount_scale, status
			)
			VALUES ($1::uuid, $2, $3::date, $4, $5, $6, $7, 'PLANNED')`,
			result.ID, i+1, dueOn, result.InstallmentAmount, feeShares[i], result.Currency, result.Scale,
		); err != nil {
			return Quota{}, fmt.Errorf("pool: insert schedule %d: %w", i+1, err)
		}
	}

	if err := completeCommand(ctx, ledgerTx, ScopeCreateQuota, key, statusCreated, result); err != nil {
		return Quota{}, err
	}
	return result, nil
}

// GetQuota loads one quota by id.
func GetQuota(ctx context.Context, tx *database.Tx, quotaID string) (Quota, error) {
	if tx == nil {
		return Quota{}, fmt.Errorf("%w: transaction is nil", ErrInvalidInput)
	}
	poolTx, err := tx.Scoped(database.Pool)
	if err != nil {
		return Quota{}, err
	}
	quotaID = strings.TrimSpace(quotaID)
	if err := validateUUID("quota_id", quotaID); err != nil {
		return Quota{}, err
	}
	return loadQuota(ctx, poolTx, quotaID, false)
}

// TransitionQuotaState applies one allowed RFC-0001 quota state transition.
func TransitionQuotaState(ctx context.Context, tx *database.Tx, input QuotaTransitionInput) (Quota, error) {
	ledgerTx, poolTx, err := poolScopes(tx)
	if err != nil {
		return Quota{}, err
	}
	key, err := validateIdempotencyKey(input.IdempotencyKey)
	if err != nil {
		return Quota{}, err
	}
	quotaID := strings.TrimSpace(input.QuotaID)
	targetState := strings.TrimSpace(input.TargetState)
	if err := validateUUID("quota_id", quotaID); err != nil {
		return Quota{}, err
	}
	if !isValidQuotaState(targetState) {
		return Quota{}, fmt.Errorf("%w: unknown quota state %q", ErrInvalidInput, targetState)
	}

	claim, err := claimCommand(ctx, ledgerTx, ScopeTransitionQuota, key, struct {
		QuotaID     string `json:"quota_id"`
		TargetState string `json:"target_state"`
	}{QuotaID: quotaID, TargetState: targetState})
	if err != nil {
		return Quota{}, err
	}
	if claim.Replay != nil {
		result, err := replayResult[Quota](claim)
		if err != nil {
			return Quota{}, err
		}
		result.Replayed = true
		return result, nil
	}

	current, err := loadQuota(ctx, poolTx, quotaID, true)
	if err != nil {
		return Quota{}, err
	}
	if !CanTransitionQuotaState(current.State, targetState) {
		return Quota{}, fmt.Errorf(
			"%w: quota %s cannot move from %s to %s",
			ErrInvalidTransition, quotaID, current.State, targetState,
		)
	}
	result, err := loadQuotaRow(ctx, poolTx, `
		UPDATE quotas
		SET state = $2, updated_at = now()
		WHERE id = $1::uuid
		RETURNING `+quotaColumns, quotaID, targetState)
	if err != nil {
		return Quota{}, fmt.Errorf("pool: update quota state: %w", err)
	}
	if err := completeCommand(ctx, ledgerTx, ScopeTransitionQuota, key, statusOK, result); err != nil {
		return Quota{}, err
	}
	return result, nil
}

// ListSchedules returns the installment schedule for a quota ordered by period.
func ListSchedules(ctx context.Context, tx *database.Tx, quotaID string) ([]Schedule, error) {
	if tx == nil {
		return nil, fmt.Errorf("%w: transaction is nil", ErrInvalidInput)
	}
	poolTx, err := tx.Scoped(database.Pool)
	if err != nil {
		return nil, err
	}
	quotaID = strings.TrimSpace(quotaID)
	if err := validateUUID("quota_id", quotaID); err != nil {
		return nil, err
	}
	var exists bool
	if err := poolTx.QueryRow(ctx, `
		SELECT EXISTS (SELECT 1 FROM quotas WHERE id = $1::uuid)`, quotaID).Scan(&exists); err != nil {
		return nil, fmt.Errorf("pool: check quota: %w", err)
	}
	if !exists {
		return nil, fmt.Errorf("%w: %s", ErrQuotaNotFound, quotaID)
	}

	rows, err := poolTx.Query(ctx, `
		SELECT id::text, quota_id::text, period_no, due_on::text, amount::bigint,
		       fee_amount::bigint, currency, amount_scale, status, paid_at, created_at, updated_at
		FROM schedules
		WHERE quota_id = $1::uuid
		ORDER BY period_no`, quotaID)
	if err != nil {
		return nil, fmt.Errorf("pool: list schedules: %w", err)
	}
	defer rows.Close()

	schedules := make([]Schedule, 0)
	for rows.Next() {
		var schedule Schedule
		var paidAt sql.NullTime
		if err := rows.Scan(
			&schedule.ID,
			&schedule.QuotaID,
			&schedule.PeriodNo,
			&schedule.DueOn,
			&schedule.Amount,
			&schedule.FeeAmount,
			&schedule.Currency,
			&schedule.Scale,
			&schedule.Status,
			&paidAt,
			&schedule.CreatedAt,
			&schedule.UpdatedAt,
		); err != nil {
			return nil, fmt.Errorf("pool: scan schedule: %w", err)
		}
		if paidAt.Valid {
			paid := paidAt.Time
			schedule.PaidAt = &paid
		}
		schedules = append(schedules, schedule)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("pool: iterate schedules: %w", err)
	}
	return schedules, nil
}

func loadQuota(ctx context.Context, poolTx *database.ModuleTx, quotaID string, forUpdate bool) (Quota, error) {
	query := `
		SELECT ` + quotaColumns + `
		FROM quotas
		WHERE id = $1::uuid`
	if forUpdate {
		query += ` FOR UPDATE`
	}
	return loadQuotaRow(ctx, poolTx, query, quotaID)
}

func loadQuotaRow(ctx context.Context, poolTx *database.ModuleTx, query string, args ...any) (Quota, error) {
	var quota Quota
	err := poolTx.QueryRow(ctx, query, args...).Scan(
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
		if errors.Is(err, pgx.ErrNoRows) {
			return Quota{}, fmt.Errorf("%w", ErrQuotaNotFound)
		}
		return Quota{}, fmt.Errorf("pool: load quota: %w", err)
	}
	return quota, nil
}

func loadPool(ctx context.Context, poolTx *database.ModuleTx, poolID string, forUpdate bool) (Pool, error) {
	query := `
		SELECT ` + poolColumns + `
		FROM pools
		WHERE id = $1::uuid`
	if forUpdate {
		query += ` FOR UPDATE`
	}
	var result Pool
	if err := scanPool(poolTx.QueryRow(ctx, query, poolID), &result); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Pool{}, fmt.Errorf("%w: %s", ErrPoolNotFound, poolID)
		}
		return Pool{}, fmt.Errorf("pool: load pool: %w", err)
	}
	return result, nil
}

func scanPool(row pgx.Row, pool *Pool) error {
	return row.Scan(
		&pool.ID,
		&pool.Code,
		&pool.Name,
		&pool.Currency,
		&pool.Scale,
		&pool.DeliveryStrategy,
		&pool.Status,
		&pool.BranchID,
		&pool.PolicyVersion,
		&pool.StartsOn,
		&pool.EndsOn,
		&pool.CreatedAt,
		&pool.UpdatedAt,
	)
}

func scanPoolRow(row pgx.Row) (Pool, error) {
	var result Pool
	err := scanPool(row, &result)
	return result, err
}
