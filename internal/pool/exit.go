package pool

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/ugurkorkmaz/tranche/internal/database"
	"github.com/ugurkorkmaz/tranche/internal/ledger"
)

const (
	// ScopeRequestExit is the idempotency scope for RequestExit.
	ScopeRequestExit = "pool.request_exit"
	// ScopeSettleExitInstallment is the idempotency scope for SettleExitInstallment.
	ScopeSettleExitInstallment = "pool.settle_exit_installment"
	// ReasonCodeEarlyExit is stored on early exit rows by default.
	ReasonCodeEarlyExit = "EARLY_EXIT"

	// SettlementModeLumpSum settles the exit in one payout.
	SettlementModeLumpSum = "LUMP_SUM"
	// SettlementModeInstallments splits the exit into installment rows.
	SettlementModeInstallments = "INSTALLMENTS"

	// InstallmentTriggerFixedDate uses calendar due dates.
	InstallmentTriggerFixedDate = "FIXED_DATE"
	// InstallmentTriggerLiquidity uses pool liquidity to trigger payments.
	InstallmentTriggerLiquidity = "LIQUIDITY_TRIGGERED"
	// InstallmentTriggerHybrid combines fixed dates with liquidity triggers.
	InstallmentTriggerHybrid = "HYBRID"

	// ExitStateRequested means the exit was requested and not settled yet.
	ExitStateRequested = "REQUESTED"
	// ExitStateSettling means some exit installments are paid.
	ExitStateSettling = "SETTLING"
	// ExitStateSettled means all exit amounts are paid.
	ExitStateSettled = "SETTLED"

	// InstallmentStatusPlanned means the installment is not paid yet.
	InstallmentStatusPlanned = "PLANNED"
	// InstallmentStatusPaid means the installment is paid.
	InstallmentStatusPaid = "PAID"
)

var (
	// ErrInvalidExit means an early exit request or state is not valid.
	ErrInvalidExit = errors.New("pool: invalid early exit")
	// ErrExitNotFound means the requested exit does not exist.
	ErrExitNotFound = errors.New("pool: exit not found")
	// ErrExitInProgress means the quota already has an open exit.
	ErrExitInProgress = errors.New("pool: exit already in progress")
)

// ExitInstallment is one row of an installment early-exit plan.
type ExitInstallment struct {
	ID            string     `json:"id"`
	ExitID        string     `json:"exit_id"`
	InstallmentNo int32      `json:"installment_no"`
	Amount        int64      `json:"amount"`
	Currency      string     `json:"currency"`
	Scale         int32      `json:"scale"`
	DueOn         string     `json:"due_on,omitempty"`
	Status        string     `json:"status"`
	PaidAt        *time.Time `json:"paid_at,omitempty"`
	CreatedAt     time.Time  `json:"created_at"`
	UpdatedAt     time.Time  `json:"updated_at"`
}

// Exit is one early-exit plan with its optional installment rows.
type Exit struct {
	Replayed           bool              `json:"-"`
	ID                 string            `json:"id"`
	QuotaID            string            `json:"quota_id"`
	SettlementMode     string            `json:"settlement_mode"`
	InstallmentTrigger string            `json:"installment_trigger,omitempty"`
	MaxMonths          int32             `json:"max_months,omitempty"`
	PrincipalBase      int64             `json:"principal_base"`
	WithheldAmount     int64             `json:"withheld_amount"`
	SettlementAmount   int64             `json:"settlement_amount"`
	PaidAmount         int64             `json:"paid_amount"`
	Currency           string            `json:"currency"`
	Scale              int32             `json:"scale"`
	State              string            `json:"state"`
	PolicyVersion      string            `json:"policy_version"`
	ReasonCode         string            `json:"reason_code"`
	CreatedAt          time.Time         `json:"created_at"`
	UpdatedAt          time.Time         `json:"updated_at"`
	Installments       []ExitInstallment `json:"installments"`
}

// RequestExitInput creates a lump-sum or installment early-exit plan.
type RequestExitInput struct {
	IdempotencyKey     string
	QuotaID            string
	SettlementMode     string
	InstallmentTrigger string
	MaxMonths          int32
	PrincipalBase      int64
	WithheldAmount     int64
	SettlementAmount   int64
	PolicyVersion      string
	ReasonCode         string
	FirstDueOn         string
}

// SettleExitInstallmentInput marks one installment paid and updates the exit.
type SettleExitInstallmentInput struct {
	IdempotencyKey string
	ExitID         string
	InstallmentNo  int32
	PaidAt         *time.Time
}

// RequestExit validates paid-in principal, checks the collateral gate, and
// stores an early-exit plan.
func RequestExit(ctx context.Context, tx *database.Tx, gate CollateralGate, input RequestExitInput) (Exit, error) {
	ledgerTx, poolTx, err := poolScopes(tx)
	if err != nil {
		return Exit{}, err
	}
	if gate == nil {
		return Exit{}, fmt.Errorf("%w: collateral gate is required", ErrInvalidInput)
	}
	key, err := validateIdempotencyKey(input.IdempotencyKey)
	if err != nil {
		return Exit{}, err
	}
	quotaID := strings.TrimSpace(input.QuotaID)
	if err := validateUUID("quota_id", quotaID); err != nil {
		return Exit{}, err
	}
	mode := strings.TrimSpace(input.SettlementMode)
	trigger := strings.TrimSpace(input.InstallmentTrigger)
	policyVersion := strings.TrimSpace(input.PolicyVersion)
	reasonCode := strings.TrimSpace(input.ReasonCode)
	if reasonCode == "" {
		reasonCode = ReasonCodeEarlyExit
	}
	firstDueOn, err := parseOptionalDate("first_due_on", input.FirstDueOn)
	if err != nil {
		return Exit{}, fmt.Errorf("%w: %v", ErrInvalidExit, err)
	}
	if input.PrincipalBase <= 0 {
		return Exit{}, fmt.Errorf("%w: principal_base must be positive", ErrInvalidExit)
	}
	if input.WithheldAmount < 0 || input.SettlementAmount < 0 {
		return Exit{}, fmt.Errorf("%w: withheld and settlement amounts must not be negative", ErrInvalidExit)
	}
	if input.WithheldAmount > math.MaxInt64-input.SettlementAmount ||
		input.WithheldAmount+input.SettlementAmount != input.PrincipalBase {
		return Exit{}, fmt.Errorf(
			"%w: withheld_amount %d + settlement_amount %d must equal principal_base %d",
			ErrInvalidExit, input.WithheldAmount, input.SettlementAmount, input.PrincipalBase,
		)
	}

	switch mode {
	case SettlementModeLumpSum:
		return Exit{}, fmt.Errorf(
			"%w: lump-sum exit settlement is not available; request INSTALLMENTS",
			ErrInvalidExit,
		)
	case SettlementModeInstallments:
		if trigger != InstallmentTriggerFixedDate &&
			trigger != InstallmentTriggerLiquidity &&
			trigger != InstallmentTriggerHybrid {
			return Exit{}, fmt.Errorf("%w: invalid installment trigger %q", ErrInvalidExit, trigger)
		}
		if input.MaxMonths <= 0 {
			return Exit{}, fmt.Errorf("%w: max_months must be positive for installments", ErrInvalidExit)
		}
		if input.SettlementAmount <= 0 || int64(input.MaxMonths) > input.SettlementAmount {
			return Exit{}, fmt.Errorf("%w: settlement_amount cannot be split into %d installments", ErrInvalidExit, input.MaxMonths)
		}
	default:
		return Exit{}, fmt.Errorf("%w: invalid settlement mode %q", ErrInvalidExit, mode)
	}

	claim, err := claimCommand(ctx, ledgerTx, ScopeRequestExit, key, struct {
		QuotaID            string `json:"quota_id"`
		SettlementMode     string `json:"settlement_mode"`
		InstallmentTrigger string `json:"installment_trigger,omitempty"`
		MaxMonths          int32  `json:"max_months,omitempty"`
		PrincipalBase      int64  `json:"principal_base"`
		WithheldAmount     int64  `json:"withheld_amount"`
		SettlementAmount   int64  `json:"settlement_amount"`
		PolicyVersion      string `json:"policy_version,omitempty"`
		ReasonCode         string `json:"reason_code"`
		FirstDueOn         string `json:"first_due_on,omitempty"`
	}{
		QuotaID:            quotaID,
		SettlementMode:     mode,
		InstallmentTrigger: trigger,
		MaxMonths:          input.MaxMonths,
		PrincipalBase:      input.PrincipalBase,
		WithheldAmount:     input.WithheldAmount,
		SettlementAmount:   input.SettlementAmount,
		PolicyVersion:      policyVersion,
		ReasonCode:         reasonCode,
		FirstDueOn:         firstDueOn,
	})
	if err != nil {
		return Exit{}, err
	}
	if claim.Replay != nil {
		result, err := replayResult[Exit](claim)
		if err != nil {
			return Exit{}, err
		}
		result.Replayed = true
		return result, nil
	}

	poolID, err := poolIDForQuota(ctx, poolTx, quotaID)
	if err != nil {
		return Exit{}, err
	}
	if _, _, err := lockPoolForCommand(ctx, poolTx, ledgerTx, poolID); err != nil {
		return Exit{}, err
	}
	quota, err := loadQuota(ctx, poolTx, quotaID, true)
	if err != nil {
		return Exit{}, err
	}
	if quota.State != QuotaStateActive && quota.State != QuotaStateDelivered {
		return Exit{}, fmt.Errorf(
			"%w: quota %s in state %s cannot request an early exit",
			ErrInvalidExit, quota.ID, quota.State,
		)
	}
	if quota.PaidAmount <= 0 {
		return Exit{}, fmt.Errorf("%w: quota %s has no paid-in principal", ErrInvalidExit, quota.ID)
	}
	if input.PrincipalBase != quota.PaidAmount {
		return Exit{}, fmt.Errorf(
			"%w: principal_base %d must equal paid-in principal %d",
			ErrInvalidExit, input.PrincipalBase, quota.PaidAmount,
		)
	}
	if policyVersion == "" {
		policyVersion = quota.PolicyVersion
	}
	if policyVersion == "" {
		return Exit{}, fmt.Errorf("%w: policy_version is required", ErrInvalidExit)
	}
	if err := gate.VerifyExitCollateral(ctx, tx, ExitCollateralCheckInput{
		Quota:            quota,
		PrincipalBase:    input.PrincipalBase,
		SettlementAmount: input.SettlementAmount,
		WithheldAmount:   input.WithheldAmount,
		SettlementMode:   mode,
	}); err != nil {
		return Exit{}, fmt.Errorf("%w: %w", ErrCollateralNotVerified, err)
	}

	var inProgress bool
	if err := poolTx.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM exits
			WHERE quota_id = $1::uuid AND state IN ('REQUESTED', 'APPROVED', 'SETTLING')
		)`, quota.ID).Scan(&inProgress); err != nil {
		return Exit{}, fmt.Errorf("pool: check open exits: %w", err)
	}
	if inProgress {
		return Exit{}, fmt.Errorf("%w: %s", ErrExitInProgress, quota.ID)
	}

	var maxMonthsArg any
	if mode == SettlementModeInstallments {
		maxMonthsArg = input.MaxMonths
	}
	result := Exit{
		QuotaID:            quota.ID,
		SettlementMode:     mode,
		InstallmentTrigger: trigger,
		MaxMonths:          input.MaxMonths,
		PrincipalBase:      input.PrincipalBase,
		WithheldAmount:     input.WithheldAmount,
		SettlementAmount:   input.SettlementAmount,
		PaidAmount:         0,
		Currency:           quota.Currency,
		Scale:              quota.Scale,
		State:              ExitStateRequested,
		PolicyVersion:      policyVersion,
		ReasonCode:         reasonCode,
	}
	err = poolTx.QueryRow(ctx, `
		INSERT INTO exits (
			quota_id, settlement_mode, installment_trigger, max_months,
			principal_base, withheld_amount, settlement_amount,
			currency, amount_scale, state, policy_version, reason_code
		)
		VALUES ($1::uuid, $2, NULLIF($3, ''), $4, $5, $6, $7, $8, $9, 'REQUESTED', $10, $11)
		RETURNING id::text, created_at, updated_at`,
		result.QuotaID,
		result.SettlementMode,
		result.InstallmentTrigger,
		maxMonthsArg,
		result.PrincipalBase,
		result.WithheldAmount,
		result.SettlementAmount,
		result.Currency,
		result.Scale,
		result.PolicyVersion,
		result.ReasonCode,
	).Scan(&result.ID, &result.CreatedAt, &result.UpdatedAt)
	if err != nil {
		return Exit{}, fmt.Errorf("pool: insert exit: %w", err)
	}

	result.Installments = make([]ExitInstallment, 0)
	if mode == SettlementModeInstallments {
		base := result.SettlementAmount / int64(input.MaxMonths)
		remainder := result.SettlementAmount % int64(input.MaxMonths)
		var parsedStart time.Time
		if trigger == InstallmentTriggerFixedDate || trigger == InstallmentTriggerHybrid {
			startDate := firstDueOn
			if startDate == "" {
				startDate = time.Now().UTC().Format(dateLayout)
			}
			parsedStart, err = parseDate(startDate)
			if err != nil {
				return Exit{}, fmt.Errorf("%w: parse first_due_on: %v", ErrInvalidExit, err)
			}
		}
		for i := int32(0); i < input.MaxMonths; i++ {
			amount := base
			if i == input.MaxMonths-1 {
				amount += remainder
			}
			periodDueOn := ""
			if trigger == InstallmentTriggerFixedDate || trigger == InstallmentTriggerHybrid {
				periodDueOn = addMonthsClamped(parsedStart, int(i)).Format(dateLayout)
			}
			inst, err := insertExitInstallment(ctx, poolTx, result, i+1, amount, periodDueOn)
			if err != nil {
				return Exit{}, err
			}
			result.Installments = append(result.Installments, inst)
		}
	}
	if err := completeCommand(ctx, ledgerTx, ScopeRequestExit, key, statusCreated, result); err != nil {
		return Exit{}, err
	}
	return result, nil
}

func insertExitInstallment(ctx context.Context, poolTx *database.ModuleTx, exit Exit, number int32, amount int64, dueOn string) (ExitInstallment, error) {
	inst := ExitInstallment{
		ExitID:        exit.ID,
		InstallmentNo: number,
		Amount:        amount,
		Currency:      exit.Currency,
		Scale:         exit.Scale,
		DueOn:         dueOn,
		Status:        InstallmentStatusPlanned,
	}
	err := poolTx.QueryRow(ctx, `
		INSERT INTO exit_installments (
			exit_id, installment_no, amount, currency, amount_scale, due_on, status
		)
		VALUES ($1::uuid, $2, $3, $4, $5, NULLIF($6, '')::date, 'PLANNED')
		RETURNING id::text, created_at, updated_at`,
		inst.ExitID, inst.InstallmentNo, inst.Amount, inst.Currency, inst.Scale, inst.DueOn,
	).Scan(&inst.ID, &inst.CreatedAt, &inst.UpdatedAt)
	if err != nil {
		return ExitInstallment{}, fmt.Errorf("pool: insert exit installment %d: %w", number, err)
	}
	return inst, nil
}

// SettleExitInstallment marks one installment paid, updates paid_amount, and
// settles the exit and quota when the last installment is paid.
func SettleExitInstallment(ctx context.Context, tx *database.Tx, input SettleExitInstallmentInput) (Exit, error) {
	ledgerTx, poolTx, err := poolScopes(tx)
	if err != nil {
		return Exit{}, err
	}
	key, err := validateIdempotencyKey(input.IdempotencyKey)
	if err != nil {
		return Exit{}, err
	}
	exitID := strings.TrimSpace(input.ExitID)
	if err := validateUUID("exit_id", exitID); err != nil {
		return Exit{}, err
	}
	if input.InstallmentNo <= 0 {
		return Exit{}, fmt.Errorf("%w: installment_no must be positive", ErrInvalidExit)
	}
	var paidAtArg string
	if input.PaidAt != nil && !input.PaidAt.IsZero() {
		paidAtArg = input.PaidAt.UTC().Format(time.RFC3339Nano)
	}
	claim, err := claimCommand(ctx, ledgerTx, ScopeSettleExitInstallment, key, struct {
		ExitID        string `json:"exit_id"`
		InstallmentNo int32  `json:"installment_no"`
		PaidAt        string `json:"paid_at,omitempty"`
	}{ExitID: exitID, InstallmentNo: input.InstallmentNo, PaidAt: paidAtArg})
	if err != nil {
		return Exit{}, err
	}
	if claim.Replay != nil {
		result, err := replayResult[Exit](claim)
		if err != nil {
			return Exit{}, err
		}
		result.Replayed = true
		return result, nil
	}

	var poolID, exitQuotaID string
	err = poolTx.QueryRow(ctx, `
		SELECT q.pool_id::text, e.quota_id::text
		FROM exits e
		JOIN quotas q ON q.id = e.quota_id
		WHERE e.id = $1::uuid`, exitID).Scan(&poolID, &exitQuotaID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Exit{}, fmt.Errorf("%w: %s", ErrExitNotFound, exitID)
		}
		return Exit{}, fmt.Errorf("pool: load exit owner: %w", err)
	}
	if _, _, err := lockPoolForCommand(ctx, poolTx, ledgerTx, poolID); err != nil {
		return Exit{}, err
	}
	yieldQuota, err := loadQuota(ctx, poolTx, exitQuotaID, true)
	if err != nil {
		return Exit{}, err
	}
	exit, err := loadExit(ctx, poolTx, exitID, true)
	if err != nil {
		return Exit{}, err
	}
	if exit.SettlementMode != SettlementModeInstallments {
		return Exit{}, fmt.Errorf("%w: exit %s is not installment-based", ErrInvalidExit, exit.ID)
	}
	var installment *ExitInstallment
	for i := range exit.Installments {
		if exit.Installments[i].InstallmentNo == input.InstallmentNo {
			installment = &exit.Installments[i]
			break
		}
	}
	if installment == nil {
		return Exit{}, fmt.Errorf("%w: installment %d not found on exit %s", ErrInvalidExit, input.InstallmentNo, exit.ID)
	}
	if installment.Status == InstallmentStatusPaid {
		return Exit{}, fmt.Errorf("%w: installment %d is already paid", ErrInvalidExit, input.InstallmentNo)
	}
	if installment.Status != InstallmentStatusPlanned && installment.Status != "DUE" {
		return Exit{}, fmt.Errorf("%w: installment %d is %s", ErrInvalidExit, input.InstallmentNo, installment.Status)
	}
	if exit.PaidAmount > math.MaxInt64-installment.Amount ||
		exit.PaidAmount+installment.Amount > exit.SettlementAmount {
		return Exit{}, fmt.Errorf("%w: paying installment would exceed settlement_amount", ErrInvalidExit)
	}
	paidAt := time.Now().UTC()
	if input.PaidAt != nil && !input.PaidAt.IsZero() {
		paidAt = input.PaidAt.UTC()
	}
	unpaidCount := 0
	for _, inst := range exit.Installments {
		if inst.Status != InstallmentStatusPaid {
			unpaidCount++
		}
	}
	isFinal := unpaidCount == 1
	if _, err := poolTx.Exec(ctx, `
		UPDATE exit_installments
		SET status = 'PAID', paid_at = $3, updated_at = now()
		WHERE exit_id = $1::uuid AND installment_no = $2`,
		exit.ID, input.InstallmentNo, paidAt); err != nil {
		return Exit{}, fmt.Errorf("pool: mark exit installment paid: %w", err)
	}

	newPaid := exit.PaidAmount + installment.Amount
	var remaining int
	if err := poolTx.QueryRow(ctx, `
		SELECT count(*) FROM exit_installments
		WHERE exit_id = $1::uuid AND status <> 'PAID'`, exit.ID).Scan(&remaining); err != nil {
		return Exit{}, fmt.Errorf("pool: count unpaid installments: %w", err)
	}
	newState := ExitStateSettling
	if remaining == 0 {
		newState = ExitStateSettled
	}
	if _, err := poolTx.Exec(ctx, `
		UPDATE exits
		SET paid_amount = $2, state = $3, updated_at = now()
		WHERE id = $1::uuid`, exit.ID, newPaid, newState); err != nil {
		return Exit{}, fmt.Errorf("pool: update exit after installment: %w", err)
	}
	if newState == ExitStateSettled {
		if !CanTransitionQuotaState(yieldQuota.State, QuotaStateEarlyExitSettled) {
			return Exit{}, fmt.Errorf(
				"%w: quota %s cannot move from %s to %s",
				ErrInvalidTransition, yieldQuota.ID, yieldQuota.State, QuotaStateEarlyExitSettled,
			)
		}
		if _, err := poolTx.Exec(ctx, `
			UPDATE quotas
			SET state = $2, updated_at = now()
			WHERE id = $1::uuid`, yieldQuota.ID, QuotaStateEarlyExitSettled); err != nil {
			return Exit{}, fmt.Errorf("pool: settle quota early exit: %w", err)
		}
	}

	settleAmount := installment.Amount
	postings := []ledger.PostingInput{
		{AccountCode: "participant_savings", Debit: settleAmount},
	}
	if isFinal && exit.WithheldAmount > 0 {
		withheld := exit.WithheldAmount
		postings[0].Debit = settleAmount + withheld
		postings = append(postings,
			ledger.PostingInput{AccountCode: "reserve_buffer", Debit: withheld},
			ledger.PostingInput{AccountCode: "pool_retained_surplus", Credit: withheld},
			ledger.PostingInput{AccountCode: "pool_cash", Credit: settleAmount + withheld},
		)
	} else {
		postings = append(postings, ledger.PostingInput{AccountCode: "pool_cash", Credit: settleAmount})
	}
	if _, err := ledger.PostPoolTransactionInCommand(
		ctx,
		ledgerTx,
		ScopeSettleExitInstallment,
		key,
		poolID,
		ledger.KindEarlyExit,
		ledger.TransactionInput{
			Reference:     fmt.Sprintf("exit:%s:%d", exit.ID, input.InstallmentNo),
			Description:   fmt.Sprintf("Early exit settlement %s installment %d", exit.ID, input.InstallmentNo),
			Currency:      exit.Currency,
			Scale:         exit.Scale,
			PolicyVersion: exit.PolicyVersion,
			ReasonCode:    exit.ReasonCode,
			OccurredAt:    &paidAt,
			Postings:      postings,
		},
	); err != nil {
		return Exit{}, err
	}
	if isFinal && exit.WithheldAmount > 0 {
		if err := retainExitWithheldInReserve(ctx, tx, poolID, exit); err != nil {
			return Exit{}, err
		}
	}

	updated, err := loadExit(ctx, poolTx, exit.ID, false)
	if err != nil {
		return Exit{}, err
	}
	if err := completeCommand(ctx, ledgerTx, ScopeSettleExitInstallment, key, statusOK, updated); err != nil {
		return Exit{}, err
	}
	return updated, nil
}

func retainExitWithheldInReserve(ctx context.Context, tx *database.Tx, poolID string, exit Exit) error {
	liquidityTx, err := tx.Scoped(database.Liquidity)
	if err != nil {
		return err
	}
	var (
		reserveID string
		currency  string
		scale     int32
	)
	err = liquidityTx.QueryRow(ctx, `
		SELECT id::text, currency, amount_scale
		FROM reserves
		WHERE pool_id = $1::uuid
		FOR UPDATE`, poolID).Scan(&reserveID, &currency, &scale)
	switch {
	case err == nil:
		if currency != exit.Currency || scale != exit.Scale {
			return fmt.Errorf(
				"%w: reserve currency/scale %s/%d does not match exit %s/%d",
				ErrInvalidExit, currency, scale, exit.Currency, exit.Scale,
			)
		}
		if _, err := liquidityTx.Exec(ctx, `
			UPDATE reserves
			SET available_amount = available_amount + $2, updated_at = now()
			WHERE id = $1::uuid`, reserveID, exit.WithheldAmount); err != nil {
			return fmt.Errorf("pool: retain exit withheld in reserve: %w", err)
		}
		return nil
	case errors.Is(err, pgx.ErrNoRows):
		if _, err := liquidityTx.Exec(ctx, `
			INSERT INTO reserves (
				pool_id, currency, amount_scale, target_amount, available_amount, policy_version
			)
			VALUES ($1::uuid, $2, $3, 0, $4, $5)`,
			poolID, exit.Currency, exit.Scale, exit.WithheldAmount, exit.PolicyVersion); err != nil {
			return fmt.Errorf("pool: create reserve for exit withheld: %w", err)
		}
		return nil
	default:
		return fmt.Errorf("pool: load reserve for exit withheld: %w", err)
	}
}

// GetExit loads one early-exit plan and its installments.
func GetExit(ctx context.Context, tx *database.Tx, exitID string) (Exit, error) {
	if tx == nil {
		return Exit{}, fmt.Errorf("%w: transaction is nil", ErrInvalidInput)
	}
	poolTx, err := tx.Scoped(database.Pool)
	if err != nil {
		return Exit{}, err
	}
	exitID = strings.TrimSpace(exitID)
	if err := validateUUID("exit_id", exitID); err != nil {
		return Exit{}, err
	}
	return loadExit(ctx, poolTx, exitID, false)
}

func loadExit(ctx context.Context, poolTx *database.ModuleTx, exitID string, forUpdate bool) (Exit, error) {
	query := `
		SELECT id::text, quota_id::text, settlement_mode,
		       COALESCE(installment_trigger, ''), COALESCE(max_months, 0),
		       principal_base::bigint, withheld_amount::bigint,
		       settlement_amount::bigint, paid_amount::bigint,
		       currency, amount_scale, state, policy_version, reason_code,
		       created_at, updated_at
		FROM exits
		WHERE id = $1::uuid`
	if forUpdate {
		query += ` FOR UPDATE`
	}
	var exit Exit
	err := poolTx.QueryRow(ctx, query, exitID).Scan(
		&exit.ID,
		&exit.QuotaID,
		&exit.SettlementMode,
		&exit.InstallmentTrigger,
		&exit.MaxMonths,
		&exit.PrincipalBase,
		&exit.WithheldAmount,
		&exit.SettlementAmount,
		&exit.PaidAmount,
		&exit.Currency,
		&exit.Scale,
		&exit.State,
		&exit.PolicyVersion,
		&exit.ReasonCode,
		&exit.CreatedAt,
		&exit.UpdatedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Exit{}, fmt.Errorf("%w: %s", ErrExitNotFound, exitID)
		}
		return Exit{}, fmt.Errorf("pool: load exit: %w", err)
	}

	rows, err := poolTx.Query(ctx, `
		SELECT id::text, exit_id::text, installment_no, amount::bigint,
		       currency, amount_scale, COALESCE(due_on::text, ''),
		       status, paid_at, created_at, updated_at
		FROM exit_installments
		WHERE exit_id = $1::uuid
		ORDER BY installment_no`, exitID)
	if err != nil {
		return Exit{}, fmt.Errorf("pool: list exit installments: %w", err)
	}
	defer rows.Close()
	exit.Installments = make([]ExitInstallment, 0)
	for rows.Next() {
		var inst ExitInstallment
		var paidAt sql.NullTime
		if err := rows.Scan(
			&inst.ID,
			&inst.ExitID,
			&inst.InstallmentNo,
			&inst.Amount,
			&inst.Currency,
			&inst.Scale,
			&inst.DueOn,
			&inst.Status,
			&paidAt,
			&inst.CreatedAt,
			&inst.UpdatedAt,
		); err != nil {
			return Exit{}, fmt.Errorf("pool: scan exit installment: %w", err)
		}
		if paidAt.Valid {
			paid := paidAt.Time
			inst.PaidAt = &paid
		}
		exit.Installments = append(exit.Installments, inst)
	}
	if err := rows.Err(); err != nil {
		return Exit{}, fmt.Errorf("pool: iterate exit installments: %w", err)
	}
	return exit, nil
}
