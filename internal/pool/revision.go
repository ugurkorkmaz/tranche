package pool

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	commonv1 "github.com/ugurkorkmaz/tranche/gen/go/tranche/common/v1"
	policyv1 "github.com/ugurkorkmaz/tranche/gen/go/tranche/policy/v1"
	"github.com/ugurkorkmaz/tranche/internal/database"
	"github.com/ugurkorkmaz/tranche/internal/policy"
)

const (
	// ScopeReviseQuota is the idempotency scope for ReviseQuota.
	ScopeReviseQuota = "pool.revise_quota"
	// ReasonCodeRevision is stored on immutable quota revision rows.
	ReasonCodeRevision = "REVISION"
)

var (
	// ErrInvalidRevision means a revision request cannot be applied.
	ErrInvalidRevision = errors.New("pool: invalid quota revision")
	// ErrPolicyRejected means a delivery or revision policy rejected the command.
	ErrPolicyRejected = errors.New("pool: policy rejected command")
)

// QuotaRevision is one immutable quota change record.
type QuotaRevision struct {
	ID                   string    `json:"id"`
	QuotaID              string    `json:"quota_id"`
	EffectivePeriod      int32     `json:"effective_period"`
	OldTargetAmount      int64     `json:"old_target_amount"`
	NewTargetAmount      int64     `json:"new_target_amount"`
	OldInstallmentAmount int64     `json:"old_installment_amount"`
	NewInstallmentAmount int64     `json:"new_installment_amount"`
	OldTermMonths        int32     `json:"old_term_months"`
	NewTermMonths        int32     `json:"new_term_months"`
	Currency             string    `json:"currency"`
	Scale                int32     `json:"scale"`
	BranchID             string    `json:"branch_id,omitempty"`
	PolicyVersion        string    `json:"policy_version"`
	ReasonCode           string    `json:"reason_code"`
	CreatedAt            time.Time `json:"created_at"`
}

// ReviseQuotaInput changes future quota terms while preserving past rows.
type ReviseQuotaInput struct {
	IdempotencyKey       string
	QuotaID              string
	EffectivePeriod      int32
	NewTargetAmount      int64
	NewInstallmentAmount int64
	NewTermMonths        int32
	ReasonCode           string
	PolicyKey            string
	PolicyVersion        int32
	InputSchemaVersion   string
	Clock                *policyv1.EvalClockContext
}

// ReviseQuotaResult reports the immutable revision and updated quota.
type ReviseQuotaResult struct {
	Replayed bool          `json:"-"`
	Revision QuotaRevision `json:"revision"`
	Quota    Quota         `json:"quota"`
}

// ReviseQuota inserts an immutable revision, updates the quota target/term
// fields, and updates only future PLANNED schedule rows.
func ReviseQuota(ctx context.Context, tx *database.Tx, engine *policy.Engine, input ReviseQuotaInput) (ReviseQuotaResult, error) {
	ledgerTx, poolTx, err := poolScopes(tx)
	if err != nil {
		return ReviseQuotaResult{}, err
	}
	key, err := validateIdempotencyKey(input.IdempotencyKey)
	if err != nil {
		return ReviseQuotaResult{}, err
	}
	quotaID := strings.TrimSpace(input.QuotaID)
	if err := validateUUID("quota_id", quotaID); err != nil {
		return ReviseQuotaResult{}, err
	}
	if input.EffectivePeriod <= 0 {
		return ReviseQuotaResult{}, fmt.Errorf("%w: effective_period must be positive", ErrInvalidRevision)
	}
	if input.NewTargetAmount <= 0 || input.NewInstallmentAmount <= 0 || input.NewTermMonths <= 0 {
		return ReviseQuotaResult{}, fmt.Errorf("%w: new amounts and term must be positive", ErrInvalidRevision)
	}
	if input.NewTermMonths < input.EffectivePeriod {
		return ReviseQuotaResult{}, fmt.Errorf("%w: new_term_months must be at least effective_period", ErrInvalidRevision)
	}
	reasonCode := strings.TrimSpace(input.ReasonCode)
	if reasonCode == "" {
		reasonCode = ReasonCodeRevision
	}
	policyKey := strings.TrimSpace(input.PolicyKey)
	if (policyKey == "") != (input.PolicyVersion <= 0) {
		return ReviseQuotaResult{}, fmt.Errorf("%w: policy_key and positive policy version must be supplied together", ErrInvalidRevision)
	}
	inputSchemaVersion := strings.TrimSpace(input.InputSchemaVersion)
	if policyKey != "" {
		if engine == nil {
			return ReviseQuotaResult{}, fmt.Errorf("%w: policy engine is required", ErrInvalidInput)
		}
		if inputSchemaVersion == "" {
			inputSchemaVersion = policy.ContextSchemaVersion
		}
		if inputSchemaVersion != policy.ContextSchemaVersion {
			return ReviseQuotaResult{}, fmt.Errorf(
				"%w: input_schema_version %q is not supported", ErrInvalidInput, inputSchemaVersion,
			)
		}
	} else {
		inputSchemaVersion = ""
	}
	clockDigest, err := optionalProtoDigest(input.Clock)
	if err != nil {
		return ReviseQuotaResult{}, err
	}

	claim, err := claimCommand(ctx, ledgerTx, ScopeReviseQuota, key, struct {
		QuotaID              string `json:"quota_id"`
		EffectivePeriod      int32  `json:"effective_period"`
		NewTargetAmount      int64  `json:"new_target_amount"`
		NewInstallmentAmount int64  `json:"new_installment_amount"`
		NewTermMonths        int32  `json:"new_term_months"`
		ReasonCode           string `json:"reason_code"`
		PolicyKey            string `json:"policy_key,omitempty"`
		PolicyVersion        int32  `json:"policy_version,omitempty"`
		InputSchemaVersion   string `json:"input_schema_version,omitempty"`
		ClockDigest          []byte `json:"clock_digest,omitempty"`
	}{
		QuotaID:              quotaID,
		EffectivePeriod:      input.EffectivePeriod,
		NewTargetAmount:      input.NewTargetAmount,
		NewInstallmentAmount: input.NewInstallmentAmount,
		NewTermMonths:        input.NewTermMonths,
		ReasonCode:           reasonCode,
		PolicyKey:            policyKey,
		PolicyVersion:        input.PolicyVersion,
		InputSchemaVersion:   inputSchemaVersion,
		ClockDigest:          clockDigest,
	})
	if err != nil {
		return ReviseQuotaResult{}, err
	}
	if claim.Replay != nil {
		result, err := replayResult[ReviseQuotaResult](claim)
		if err != nil {
			return ReviseQuotaResult{}, err
		}
		result.Replayed = true
		return result, nil
	}

	quota, err := loadQuota(ctx, poolTx, quotaID, true)
	if err != nil {
		return ReviseQuotaResult{}, err
	}
	if quota.State != QuotaStateActive && quota.State != QuotaStateDelinquent && quota.State != QuotaStateEligible {
		return ReviseQuotaResult{}, fmt.Errorf(
			"%w: quota %s in state %s cannot be revised", ErrInvalidTransition, quota.ID, quota.State,
		)
	}
	if input.NewTargetAmount < quota.PaidAmount {
		return ReviseQuotaResult{}, fmt.Errorf(
			"%w: new target %d is below paid amount %d", ErrInvalidRevision, input.NewTargetAmount, quota.PaidAmount,
		)
	}
	if input.NewTargetAmount == quota.TargetAmount &&
		input.NewInstallmentAmount == quota.InstallmentAmount &&
		input.NewTermMonths == quota.InstallmentCount {
		return ReviseQuotaResult{}, fmt.Errorf("%w: revision does not change any quota term", ErrInvalidRevision)
	}
	parentPool, err := loadPool(ctx, poolTx, quota.PoolID, false)
	if err != nil {
		return ReviseQuotaResult{}, err
	}
	if parentPool.Status != PoolStatusActive {
		return ReviseQuotaResult{}, fmt.Errorf("%w: pool %s is %s", ErrPoolNotActive, parentPool.ID, parentPool.Status)
	}

	existingSchedules := make(map[int32]string)
	rows, err := poolTx.Query(ctx, `
		SELECT period_no, status
		FROM schedules
		WHERE quota_id = $1::uuid AND period_no >= $2
		ORDER BY period_no`, quota.ID, input.EffectivePeriod)
	if err != nil {
		return ReviseQuotaResult{}, fmt.Errorf("pool: load future schedules: %w", err)
	}
	for rows.Next() {
		var period int32
		var status string
		if err := rows.Scan(&period, &status); err != nil {
			rows.Close()
			return ReviseQuotaResult{}, fmt.Errorf("pool: scan future schedule: %w", err)
		}
		if status == "DUE" || status == "PAID" || status == "WAIVED" {
			rows.Close()
			return ReviseQuotaResult{}, fmt.Errorf(
				"%w: schedule %d is %s and cannot be revised", ErrInvalidRevision, period, status,
			)
		}
		existingSchedules[period] = status
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return ReviseQuotaResult{}, fmt.Errorf("pool: iterate future schedules: %w", err)
	}
	rows.Close()

	policyVersion := quota.PolicyVersion
	if policyKey != "" {
		evalContext := &policyv1.EvalContext{
			Pool: &policyv1.EvalPoolContext{
				PoolId:            parentPool.ID,
				Currency:          &commonv1.CurrencySpec{Currency: parentPool.Currency, Scale: parentPool.Scale},
				DeliveryStrategy:  parentPool.DeliveryStrategy,
				AvailablePoolCash: poolMoney(parentPool.Currency, parentPool.Scale, 0),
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
			Clock: input.Clock,
		}
		evaluation, err := policy.EvaluatePolicyInCommand(ctx, tx, engine, policy.EvalCommandInput{
			PolicyKey:          policyKey,
			Version:            input.PolicyVersion,
			InputSchemaVersion: inputSchemaVersion,
			Context:            evalContext,
		})
		if err != nil {
			return ReviseQuotaResult{}, err
		}
		if !evaluation.Result {
			return ReviseQuotaResult{}, fmt.Errorf("%w: %s", ErrPolicyRejected, evaluation.PolicyVersion)
		}
		policyVersion = evaluation.PolicyVersion
	}
	if policyVersion == "" {
		policyVersion = "v1"
	}

	revision := QuotaRevision{
		QuotaID:              quota.ID,
		EffectivePeriod:      input.EffectivePeriod,
		OldTargetAmount:      quota.TargetAmount,
		NewTargetAmount:      input.NewTargetAmount,
		OldInstallmentAmount: quota.InstallmentAmount,
		NewInstallmentAmount: input.NewInstallmentAmount,
		OldTermMonths:        quota.InstallmentCount,
		NewTermMonths:        input.NewTermMonths,
		Currency:             quota.Currency,
		Scale:                quota.Scale,
		BranchID:             quota.BranchID,
		PolicyVersion:        policyVersion,
		ReasonCode:           reasonCode,
	}
	err = poolTx.QueryRow(ctx, `
		INSERT INTO revisions (
			quota_id, effective_period,
			old_target_amount, new_target_amount,
			old_installment_amount, new_installment_amount,
			old_term_months, new_term_months,
			currency, amount_scale, branch_id, policy_version, reason_code
		)
		VALUES (
			$1::uuid, $2,
			$3, $4,
			$5, $6,
			$7, $8,
			$9, $10, NULLIF($11, '')::uuid, $12, $13
		)
		RETURNING id::text, created_at`,
		revision.QuotaID,
		revision.EffectivePeriod,
		revision.OldTargetAmount,
		revision.NewTargetAmount,
		revision.OldInstallmentAmount,
		revision.NewInstallmentAmount,
		revision.OldTermMonths,
		revision.NewTermMonths,
		revision.Currency,
		revision.Scale,
		revision.BranchID,
		revision.PolicyVersion,
		revision.ReasonCode,
	).Scan(&revision.ID, &revision.CreatedAt)
	if err != nil {
		return ReviseQuotaResult{}, fmt.Errorf("pool: insert revision: %w", err)
	}

	updatedQuota, err := loadQuotaRow(ctx, poolTx, `
		UPDATE quotas
		SET target_amount = $2,
		    installment_amount = $3,
		    installment_count = $4,
		    policy_version = $5,
		    updated_at = now()
		WHERE id = $1::uuid
		RETURNING `+quotaColumns,
		quota.ID,
		input.NewTargetAmount,
		input.NewInstallmentAmount,
		input.NewTermMonths,
		policyVersion,
	)
	if err != nil {
		return ReviseQuotaResult{}, fmt.Errorf("pool: update quota for revision: %w", err)
	}

	var startsOn time.Time
	needNewSchedules := false
	for period := input.EffectivePeriod; period <= input.NewTermMonths; period++ {
		if _, exists := existingSchedules[period]; !exists {
			needNewSchedules = true
			break
		}
	}
	if needNewSchedules {
		if parentPool.StartsOn == "" {
			return ReviseQuotaResult{}, fmt.Errorf("%w: pool starts_on is required for new schedule periods", ErrInvalidRevision)
		}
		startsOn, err = parseDate(parentPool.StartsOn)
		if err != nil {
			return ReviseQuotaResult{}, fmt.Errorf("%w: parse pool starts_on: %v", ErrInvalidRevision, err)
		}
	}

	for period := input.EffectivePeriod; period <= input.NewTermMonths; period++ {
		if _, exists := existingSchedules[period]; exists {
			if _, err := poolTx.Exec(ctx, `
				UPDATE schedules
				SET amount = $3, status = 'PLANNED', paid_at = NULL, updated_at = now()
				WHERE quota_id = $1::uuid AND period_no = $2`,
				quota.ID, period, input.NewInstallmentAmount); err != nil {
				return ReviseQuotaResult{}, fmt.Errorf("pool: update future schedule %d: %w", period, err)
			}
			continue
		}
		dueOn := addMonthsClamped(startsOn, int(period-1)).Format(dateLayout)
		if _, err := poolTx.Exec(ctx, `
			INSERT INTO schedules (
				quota_id, period_no, due_on, amount, currency, amount_scale, status
			)
			VALUES ($1::uuid, $2, $3::date, $4, $5, $6, 'PLANNED')`,
			quota.ID, period, dueOn, input.NewInstallmentAmount, quota.Currency, quota.Scale); err != nil {
			return ReviseQuotaResult{}, fmt.Errorf("pool: insert extended schedule %d: %w", period, err)
		}
	}
	for period, status := range existingSchedules {
		if period > input.NewTermMonths && status == "PLANNED" {
			if _, err := poolTx.Exec(ctx, `
				UPDATE schedules
				SET status = 'CANCELLED', updated_at = now()
				WHERE quota_id = $1::uuid AND period_no = $2`, quota.ID, period); err != nil {
				return ReviseQuotaResult{}, fmt.Errorf("pool: cancel schedule %d: %w", period, err)
			}
		}
	}

	result := ReviseQuotaResult{Revision: revision, Quota: updatedQuota}
	if err := completeCommand(ctx, ledgerTx, ScopeReviseQuota, key, statusCreated, result); err != nil {
		return ReviseQuotaResult{}, err
	}
	return result, nil
}
