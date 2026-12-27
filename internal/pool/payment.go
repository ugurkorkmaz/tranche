package pool

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/ugurkorkmaz/tranche/internal/database"
	"github.com/ugurkorkmaz/tranche/internal/ledger"
)

const (
	// ScopeRecordPayment is the idempotency scope for RecordPayment.
	ScopeRecordPayment = "pool.record_payment"
	// ReasonCodeQuotaPayment is stored on payments and their ledger transactions.
	ReasonCodeQuotaPayment = "QUOTA_PAYMENT"
)

var (
	// ErrScheduleNotFound means the quota has no schedule for the requested period.
	ErrScheduleNotFound = errors.New("pool: schedule not found")
	// ErrInvalidPayment means the payment cannot be applied to the quota.
	ErrInvalidPayment = errors.New("pool: invalid payment")
)

const scheduleColumns = `
	id::text, quota_id::text, period_no, due_on::text, amount::bigint,
	fee_amount::bigint, currency, amount_scale, status, paid_at, created_at, updated_at`

// Payment is one immutable installment payment row.
type Payment struct {
	ID                  string    `json:"id"`
	QuotaID             string    `json:"quota_id"`
	ScheduleID          string    `json:"schedule_id"`
	PeriodNo            int32     `json:"period_no"`
	Amount              int64     `json:"amount"`
	FeeAmount           int64     `json:"fee_amount"`
	TotalAmount         int64     `json:"total_amount"`
	Currency            string    `json:"currency"`
	Scale               int32     `json:"scale"`
	PaidAt              time.Time `json:"paid_at"`
	PolicyVersion       string    `json:"policy_version"`
	ReasonCode          string    `json:"reason_code"`
	Reference           string    `json:"reference,omitempty"`
	LedgerTransactionID string    `json:"ledger_transaction_id"`
	CreatedAt           time.Time `json:"created_at"`
}

// RecordPaymentInput records one full installment payment for a quota schedule.
type RecordPaymentInput struct {
	IdempotencyKey string
	QuotaID        string
	PeriodNo       int32
	PaidAt         *time.Time
	PolicyVersion  string
	Reference      string
}

// RecordPaymentResult reports the payment, updated quota, and paid schedule.
type RecordPaymentResult struct {
	Replayed bool     `json:"-"`
	Payment  Payment  `json:"payment"`
	Quota    Quota    `json:"quota"`
	Schedule Schedule `json:"schedule"`
}

// RecordPayment marks one installment schedule paid, updates quota paid_amount,
// stores an immutable payment row, and posts a balanced ledger transaction in
// one coordinator transaction.
func RecordPayment(ctx context.Context, tx *database.Tx, input RecordPaymentInput) (RecordPaymentResult, error) {
	ledgerTx, poolTx, err := poolScopes(tx)
	if err != nil {
		return RecordPaymentResult{}, err
	}
	key, err := validateIdempotencyKey(input.IdempotencyKey)
	if err != nil {
		return RecordPaymentResult{}, err
	}
	quotaID := strings.TrimSpace(input.QuotaID)
	if err := validateUUID("quota_id", quotaID); err != nil {
		return RecordPaymentResult{}, err
	}
	if input.PeriodNo <= 0 {
		return RecordPaymentResult{}, fmt.Errorf("%w: period_no must be positive", ErrInvalidInput)
	}
	policyVersionInput := strings.TrimSpace(input.PolicyVersion)
	reference := strings.TrimSpace(input.Reference)
	var paidAtInput *time.Time
	paidAtHash := ""
	if input.PaidAt != nil && !input.PaidAt.IsZero() {
		utc := input.PaidAt.UTC()
		paidAtInput = &utc
		paidAtHash = utc.Format(time.RFC3339Nano)
	}

	claim, err := claimCommand(ctx, ledgerTx, ScopeRecordPayment, key, struct {
		QuotaID       string `json:"quota_id"`
		PeriodNo      int32  `json:"period_no"`
		PaidAt        string `json:"paid_at,omitempty"`
		PolicyVersion string `json:"policy_version,omitempty"`
		Reference     string `json:"reference,omitempty"`
	}{
		QuotaID:       quotaID,
		PeriodNo:      input.PeriodNo,
		PaidAt:        paidAtHash,
		PolicyVersion: policyVersionInput,
		Reference:     reference,
	})
	if err != nil {
		return RecordPaymentResult{}, err
	}
	if claim.Replay != nil {
		result, err := replayResult[RecordPaymentResult](claim)
		if err != nil {
			return RecordPaymentResult{}, err
		}
		result.Replayed = true
		return result, nil
	}

	poolID, err := poolIDForQuota(ctx, poolTx, quotaID)
	if err != nil {
		return RecordPaymentResult{}, err
	}
	if _, _, err := lockPoolForCommand(ctx, poolTx, ledgerTx, poolID); err != nil {
		return RecordPaymentResult{}, err
	}
	quota, err := loadQuota(ctx, poolTx, quotaID, true)
	if err != nil {
		return RecordPaymentResult{}, err
	}
	if !quotaAcceptsPayment(quota.State) {
		return RecordPaymentResult{}, fmt.Errorf(
			"%w: quota %s in state %s cannot accept a payment",
			ErrInvalidTransition, quota.ID, quota.State,
		)
	}

	schedule, err := loadScheduleForPayment(ctx, poolTx, quota.ID, input.PeriodNo)
	if err != nil {
		return RecordPaymentResult{}, err
	}
	if schedule.Currency != quota.Currency || schedule.Scale != quota.Scale {
		return RecordPaymentResult{}, fmt.Errorf(
			"%w: schedule currency/scale %s/%d does not match quota %s/%d",
			ErrInvalidPayment, schedule.Currency, schedule.Scale, quota.Currency, quota.Scale,
		)
	}
	switch schedule.Status {
	case "PLANNED", "DUE":
		// Payable.
	case "PAID":
		return RecordPaymentResult{}, fmt.Errorf(
			"%w: schedule %d for quota %s is already paid",
			ErrInvalidTransition, schedule.PeriodNo, quota.ID,
		)
	default:
		return RecordPaymentResult{}, fmt.Errorf(
			"%w: schedule %d for quota %s is %s and cannot be paid",
			ErrInvalidTransition, schedule.PeriodNo, quota.ID, schedule.Status,
		)
	}
	if schedule.Amount <= 0 {
		return RecordPaymentResult{}, fmt.Errorf("%w: schedule amount must be positive", ErrInvalidPayment)
	}
	if schedule.FeeAmount < 0 {
		return RecordPaymentResult{}, fmt.Errorf("%w: schedule fee must not be negative", ErrInvalidPayment)
	}
	if quota.PaidAmount > math.MaxInt64-schedule.Amount ||
		quota.PaidAmount+schedule.Amount > quota.TargetAmount {
		return RecordPaymentResult{}, fmt.Errorf(
			"%w: payment %d would move paid amount %d above target %d",
			ErrInvalidPayment, schedule.Amount, quota.PaidAmount, quota.TargetAmount,
		)
	}
	if schedule.FeeAmount > quota.ParticipationFeeTotal-quota.FeePaidAmount {
		return RecordPaymentResult{}, fmt.Errorf(
			"%w: fee %d would move collected fee %d above total fee %d",
			ErrInvalidPayment, schedule.FeeAmount, quota.FeePaidAmount, quota.ParticipationFeeTotal,
		)
	}
	if schedule.Amount > math.MaxInt64-schedule.FeeAmount {
		return RecordPaymentResult{}, fmt.Errorf("%w: payment total overflows int64", ErrInvalidPayment)
	}
	totalCollected := schedule.Amount + schedule.FeeAmount
	policyVersion := policyVersionInput
	if policyVersion == "" {
		policyVersion = quota.PolicyVersion
	}
	if policyVersion == "" {
		return RecordPaymentResult{}, fmt.Errorf("%w: policy_version is required", ErrInvalidPayment)
	}
	paidAt := time.Now().UTC()
	if paidAtInput != nil {
		paidAt = *paidAtInput
	}
	ledgerReference := reference
	if ledgerReference == "" {
		ledgerReference = quota.QuotaNo + "/" + strconv.Itoa(int(schedule.PeriodNo))
	}
	postings := []ledger.PostingInput{
		{AccountCode: "pool_cash", Debit: totalCollected},
		{AccountCode: "participant_savings", Credit: schedule.Amount},
	}
	if schedule.FeeAmount > 0 {
		postings = append(postings, ledger.PostingInput{
			AccountCode: "org_fee_revenue", Credit: schedule.FeeAmount,
		})
	}
	ledgerTransaction, err := ledger.PostPoolTransactionInCommand(
		ctx,
		ledgerTx,
		ScopeRecordPayment,
		key,
		quota.PoolID,
		ledger.KindQuotaPayment,
		ledger.TransactionInput{
			Reference:     ledgerReference,
			Description:   fmt.Sprintf("Quota payment %s period %d", quota.QuotaNo, schedule.PeriodNo),
			Currency:      quota.Currency,
			Scale:         quota.Scale,
			PolicyVersion: policyVersion,
			ReasonCode:    ReasonCodeQuotaPayment,
			OccurredAt:    &paidAt,
			Postings:      postings,
		},
	)
	if err != nil {
		return RecordPaymentResult{}, err
	}

	updatedSchedule, err := scanSchedule(poolTx.QueryRow(ctx, `
		UPDATE schedules
		SET status = 'PAID', paid_at = $3, updated_at = now()
		WHERE id = $1::uuid AND quota_id = $2::uuid
		RETURNING `+scheduleColumns, schedule.ID, quota.ID, paidAt))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return RecordPaymentResult{}, fmt.Errorf("%w: %s period %d", ErrScheduleNotFound, quota.ID, schedule.PeriodNo)
		}
		return RecordPaymentResult{}, fmt.Errorf("pool: mark schedule paid: %w", err)
	}

	nextState := quota.State
	if nextState == QuotaStateDelinquent {
		nextState = QuotaStateActive
	}
	updatedQuota, err := loadQuotaRow(ctx, poolTx, `
		UPDATE quotas
		SET paid_amount = paid_amount + $2,
		    fee_paid_amount = fee_paid_amount + $3,
		    state = $4,
		    updated_at = now()
		WHERE id = $1::uuid
		RETURNING `+quotaColumns, quota.ID, schedule.Amount, schedule.FeeAmount, nextState)
	if err != nil {
		return RecordPaymentResult{}, fmt.Errorf("pool: update quota paid amount: %w", err)
	}

	payment := Payment{
		QuotaID:             quota.ID,
		ScheduleID:          updatedSchedule.ID,
		PeriodNo:            updatedSchedule.PeriodNo,
		Amount:              schedule.Amount,
		FeeAmount:           schedule.FeeAmount,
		TotalAmount:         totalCollected,
		Currency:            quota.Currency,
		Scale:               quota.Scale,
		PaidAt:              paidAt,
		PolicyVersion:       policyVersion,
		ReasonCode:          ReasonCodeQuotaPayment,
		Reference:           reference,
		LedgerTransactionID: ledgerTransaction.ID,
	}
	var referenceArg any
	if reference != "" {
		referenceArg = reference
	}
	if err := poolTx.QueryRow(ctx, `
		INSERT INTO payments (
			quota_id, schedule_id, period_no, amount, fee_amount, currency, amount_scale,
			paid_at, policy_version, reason_code, reference, ledger_transaction_id
		)
		VALUES ($1::uuid, $2::uuid, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12::uuid)
		RETURNING id::text, created_at`,
		payment.QuotaID, payment.ScheduleID, payment.PeriodNo, payment.Amount,
		payment.FeeAmount, payment.Currency, payment.Scale, payment.PaidAt, payment.PolicyVersion,
		payment.ReasonCode, referenceArg, payment.LedgerTransactionID,
	).Scan(&payment.ID, &payment.CreatedAt); err != nil {
		if isUniqueViolation(err) {
			return RecordPaymentResult{}, fmt.Errorf(
				"%w: schedule %d for quota %s already has a payment",
				ErrInvalidTransition, payment.PeriodNo, quota.ID,
			)
		}
		return RecordPaymentResult{}, fmt.Errorf("pool: insert payment: %w", err)
	}

	result := RecordPaymentResult{
		Payment:  payment,
		Quota:    updatedQuota,
		Schedule: updatedSchedule,
	}
	if err := completeCommand(ctx, ledgerTx, ScopeRecordPayment, key, statusCreated, result); err != nil {
		return RecordPaymentResult{}, err
	}
	return result, nil
}

func quotaAcceptsPayment(state string) bool {
	switch state {
	case QuotaStateActive,
		QuotaStateDelinquent,
		QuotaStateEligible,
		QuotaStateScheduled,
		QuotaStateDelivered,
		QuotaStateRescheduled:
		return true
	default:
		return false
	}
}

func loadScheduleForPayment(
	ctx context.Context,
	poolTx *database.ModuleTx,
	quotaID string,
	periodNo int32,
) (Schedule, error) {
	schedule, err := scanSchedule(poolTx.QueryRow(ctx, `
		SELECT `+scheduleColumns+`
		FROM schedules
		WHERE quota_id = $1::uuid AND period_no = $2
		FOR UPDATE`, quotaID, periodNo))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Schedule{}, fmt.Errorf("%w: quota %s period %d", ErrScheduleNotFound, quotaID, periodNo)
		}
		return Schedule{}, fmt.Errorf("pool: load schedule: %w", err)
	}
	return schedule, nil
}

func scanSchedule(row pgx.Row) (Schedule, error) {
	var schedule Schedule
	var paidAt sql.NullTime
	if err := row.Scan(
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
		return Schedule{}, err
	}
	if paidAt.Valid {
		paid := paidAt.Time
		schedule.PaidAt = &paid
	}
	return schedule, nil
}
