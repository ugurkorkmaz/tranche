package pool

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	policyv1 "github.com/ugurkorkmaz/tranche/internal/contracts/policy/v1"
	"github.com/ugurkorkmaz/tranche/internal/database"
	"github.com/ugurkorkmaz/tranche/internal/policy"
	runtimepkg "github.com/ugurkorkmaz/tranche/internal/runtime"
)

const (
	// ScopeReviseQuota is the idempotency scope for ReviseQuota.
	ScopeReviseQuota = "pool.revise_quota"
	// ReasonCodeRevision is stored on immutable quota revision rows.
	ReasonCodeRevision = "REVISION"
	// AuditActionQuotaRevised durably links a revision to its bound policy trace.
	AuditActionQuotaRevised = "QUOTA_REVISED"
	// AuditActionQuotaTransferred durably links a transfer to its bound policy trace.
	AuditActionQuotaTransferred = "QUOTA_TRANSFERRED"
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
	Actor                policy.Actor
	// Deprecated and ignored: caller-selected policy, reason, and clock fields
	// are never authoritative.
	ReasonCode         string
	PolicyKey          string
	PolicyVersion      int32
	InputSchemaVersion string
	Clock              *policyv1.EvalClockContext
}

// ReviseQuotaResult reports the immutable revision and updated quota.
type ReviseQuotaResult struct {
	Replayed          bool          `json:"-"`
	EvaluationTraceID string        `json:"evaluation_trace_id,omitempty"`
	Revision          QuotaRevision `json:"revision"`
	Quota             Quota         `json:"quota"`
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
	if engine == nil {
		return ReviseQuotaResult{}, fmt.Errorf("%w: policy engine is required", ErrInvalidInput)
	}
	actor := normalizePolicyActor(input.Actor)

	claim, err := claimCommand(ctx, ledgerTx, ScopeReviseQuota, key, struct {
		QuotaID              string `json:"quota_id"`
		EffectivePeriod      int32  `json:"effective_period"`
		NewTargetAmount      int64  `json:"new_target_amount"`
		NewInstallmentAmount int64  `json:"new_installment_amount"`
		NewTermMonths        int32  `json:"new_term_months"`
		ActorSubject         string `json:"actor_subject"`
	}{
		QuotaID:              quotaID,
		EffectivePeriod:      input.EffectivePeriod,
		NewTargetAmount:      input.NewTargetAmount,
		NewInstallmentAmount: input.NewInstallmentAmount,
		NewTermMonths:        input.NewTermMonths,
		ActorSubject:         actor.Subject,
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

	poolID, err := poolIDForQuota(ctx, poolTx, quotaID)
	if err != nil {
		return ReviseQuotaResult{}, err
	}
	parentPool, poolLedger, err := lockPoolForCommand(ctx, poolTx, ledgerTx, poolID)
	if err != nil {
		return ReviseQuotaResult{}, err
	}
	quota, err := loadQuota(ctx, poolTx, quotaID, true)
	if err != nil {
		return ReviseQuotaResult{}, err
	}
	if parentPool.Status != PoolStatusActive {
		return ReviseQuotaResult{}, fmt.Errorf("%w: pool %s is %s", ErrPoolNotActive, parentPool.ID, parentPool.Status)
	}
	if input.EffectivePeriod < poolLedger.OpenPeriod {
		return ReviseQuotaResult{}, fmt.Errorf(
			"%w: effective_period %d is closed; pool %s open period is %d",
			ErrInvalidRevision, input.EffectivePeriod, parentPool.ID, poolLedger.OpenPeriod,
		)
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
	existingSchedules := make(map[int32]string)
	existingFees := make(map[int32]int64)
	var prefixAmount, prefixFee int64
	rows, err := poolTx.Query(ctx, `
		SELECT period_no, status, amount::bigint, fee_amount::bigint
		FROM schedules
		WHERE quota_id = $1::uuid
		ORDER BY period_no`, quota.ID)
	if err != nil {
		return ReviseQuotaResult{}, fmt.Errorf("pool: load future schedules: %w", err)
	}
	for rows.Next() {
		var period int32
		var status string
		var amount, fee int64
		if err := rows.Scan(&period, &status, &amount, &fee); err != nil {
			rows.Close()
			return ReviseQuotaResult{}, fmt.Errorf("pool: scan future schedule: %w", err)
		}
		if period < input.EffectivePeriod {
			switch status {
			case "PAID", "PLANNED", "DUE":
				if amount > math.MaxInt64-prefixAmount {
					rows.Close()
					return ReviseQuotaResult{}, fmt.Errorf("%w: schedule total overflows int64", ErrInvalidRevision)
				}
				prefixAmount += amount
				if fee > math.MaxInt64-prefixFee {
					rows.Close()
					return ReviseQuotaResult{}, fmt.Errorf("%w: schedule fee total overflows int64", ErrInvalidRevision)
				}
				prefixFee += fee
			}
			continue
		}
		if status == "DUE" || status == "PAID" || status == "WAIVED" {
			rows.Close()
			return ReviseQuotaResult{}, fmt.Errorf(
				"%w: schedule %d is %s and cannot be revised", ErrInvalidRevision, period, status,
			)
		}
		existingSchedules[period] = status
		existingFees[period] = fee
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return ReviseQuotaResult{}, fmt.Errorf("pool: iterate future schedules: %w", err)
	}
	rows.Close()

	futureCount := int64(input.NewTermMonths-input.EffectivePeriod) + 1
	if input.NewInstallmentAmount > math.MaxInt64/futureCount {
		return ReviseQuotaResult{}, fmt.Errorf("%w: future schedule total overflows int64", ErrInvalidRevision)
	}
	futureAmount := futureCount * input.NewInstallmentAmount
	if prefixAmount > math.MaxInt64-futureAmount {
		return ReviseQuotaResult{}, fmt.Errorf("%w: schedule total overflows int64", ErrInvalidRevision)
	}
	expectedTarget := prefixAmount + futureAmount
	if expectedTarget != input.NewTargetAmount {
		return ReviseQuotaResult{}, fmt.Errorf(
			"%w: new target %d does not match paid and active schedule total %d",
			ErrInvalidRevision, input.NewTargetAmount, expectedTarget,
		)
	}
	var futureFee int64
	for period, fee := range existingFees {
		if period > input.NewTermMonths {
			continue
		}
		if fee > math.MaxInt64-futureFee {
			return ReviseQuotaResult{}, fmt.Errorf("%w: schedule fee total overflows int64", ErrInvalidRevision)
		}
		futureFee += fee
	}
	if prefixFee > math.MaxInt64-futureFee {
		return ReviseQuotaResult{}, fmt.Errorf("%w: schedule fee total overflows int64", ErrInvalidRevision)
	}
	expectedFee := prefixFee + futureFee
	if expectedFee != quota.ParticipationFeeTotal {
		return ReviseQuotaResult{}, fmt.Errorf(
			"%w: active schedule fees %d do not match participation_fee_total %d; revision would leave fees inconsistent",
			ErrInvalidRevision, expectedFee, quota.ParticipationFeeTotal,
		)
	}

	evaluation, err := evaluateBoundMutation(ctx, tx, engine, actor, policy.OperationRevision, poolLedger.OpenPeriod, parentPool, quota,
		&policyv1.EvalMutationContext{
			Operation:            policy.OperationRevision,
			EffectivePeriod:      input.EffectivePeriod,
			NewTargetAmount:      poolMoney(quota.Currency, quota.Scale, input.NewTargetAmount),
			NewInstallmentAmount: poolMoney(quota.Currency, quota.Scale, input.NewInstallmentAmount),
			NewTermMonths:        input.NewTermMonths,
		},
	)
	if err != nil {
		return ReviseQuotaResult{}, err
	}
	if !evaluation.Result {
		return ReviseQuotaResult{}, fmt.Errorf("%w: %s", ErrPolicyRejected, evaluation.PolicyVersion)
	}
	reasonCode := ReasonCodeRevision
	policyVersion := evaluation.PolicyVersion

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

	if err := writeBoundMutationAudit(ctx, tx, actor, AuditActionQuotaRevised,
		"quota_revision", revision.ID, parentPool.ID, quota.ID,
		policyVersion, evaluation.TraceID, ReasonCodeRevision); err != nil {
		return ReviseQuotaResult{}, err
	}
	result := ReviseQuotaResult{
		EvaluationTraceID: evaluation.TraceID,
		Revision:          revision,
		Quota:             updatedQuota,
	}
	if err := completeCommand(ctx, ledgerTx, ScopeReviseQuota, key, statusCreated, result); err != nil {
		return ReviseQuotaResult{}, err
	}
	return result, nil
}

func writeBoundMutationAudit(
	ctx context.Context,
	tx *database.Tx,
	actor policy.Actor,
	action, entityType, entityID, poolID, quotaID string,
	policyVersion, evaluationTraceID, reasonCode string,
) error {
	metadata, err := json.Marshal(struct {
		Operation         string `json:"operation"`
		EntityID          string `json:"entity_id"`
		PoolID            string `json:"pool_id"`
		QuotaID           string `json:"quota_id"`
		PolicyVersion     string `json:"policy_version"`
		EvaluationTraceID string `json:"evaluation_trace_id"`
	}{
		Operation:         reasonCode,
		EntityID:          entityID,
		PoolID:            poolID,
		QuotaID:           quotaID,
		PolicyVersion:     policyVersion,
		EvaluationTraceID: evaluationTraceID,
	})
	if err != nil {
		return fmt.Errorf("pool: encode bound mutation audit: %w", err)
	}
	if _, err := runtimepkg.WriteAuditLogInCommand(ctx, tx, runtimepkg.AuditLogInput{
		ActorRef:      normalizePolicyActor(actor).Subject,
		Action:        action,
		EntityType:    entityType,
		EntityID:      entityID,
		PolicyVersion: policyVersion,
		ReasonCode:    reasonCode,
		Metadata:      metadata,
	}); err != nil {
		return fmt.Errorf("pool: write bound mutation audit: %w", err)
	}
	return nil
}
