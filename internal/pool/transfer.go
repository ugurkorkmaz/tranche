package pool

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	policyv1 "github.com/ugurkorkmaz/tranche/internal/contracts/policy/v1"
	"github.com/ugurkorkmaz/tranche/internal/database"
	"github.com/ugurkorkmaz/tranche/internal/policy"
)

const (
	// ScopeTransferQuota is the idempotency scope for TransferQuota.
	ScopeTransferQuota = "pool.transfer_quota"
	// ReasonCodeTransfer is stored on quota transfer rows.
	ReasonCodeTransfer = "TRANSFER"
	// ReasonCodeTransferFee is reserved for transfer fee ledger entries.
	ReasonCodeTransferFee = "TRANSFER_FEE"

	// FeePayerNone means no transfer fee is charged.
	FeePayerNone = "NONE"
	// FeePayerTransferor means the transferor pays the transfer fee.
	FeePayerTransferor = "TRANSFEROR"
	// FeePayerTransferee means the transferee pays the transfer fee.
	FeePayerTransferee = "TRANSFEREE"
	// FeePayerShared means both sides share the transfer fee.
	FeePayerShared = "SHARED"
)

var (
	// ErrInvalidTransfer means a quota transfer request is not valid.
	ErrInvalidTransfer = errors.New("pool: invalid quota transfer")
	// ErrTransferNotFound means the requested transfer does not exist.
	ErrTransferNotFound = errors.New("pool: transfer not found")
	// ErrTransferInProgress means the quota already has an open transfer.
	ErrTransferInProgress = errors.New("pool: transfer already in progress")
	// ErrCollateralNotVerified means the collateral gate rejected the transfer.
	ErrCollateralNotVerified = errors.New("pool: transfer collateral not verified")
)

// Transfer is one quota transfer record.
type Transfer struct {
	ID                string     `json:"id"`
	QuotaID           string     `json:"quota_id"`
	FromParticipantID string     `json:"from_participant_id"`
	ToParticipantID   string     `json:"to_participant_id"`
	TransferFee       int64      `json:"transfer_fee"`
	FeePayer          string     `json:"fee_payer"`
	Currency          string     `json:"currency"`
	Scale             int32      `json:"scale"`
	State             string     `json:"state"`
	PolicyVersion     string     `json:"policy_version"`
	ReasonCode        string     `json:"reason_code"`
	CreatedAt         time.Time  `json:"created_at"`
	CompletedAt       *time.Time `json:"completed_at,omitempty"`
}

// TransferQuotaInput transfers one quota to a new participant.
type TransferQuotaInput struct {
	IdempotencyKey  string
	QuotaID         string
	ToParticipantID string
	TransferFee     int64
	FeePayer        string
	Actor           policy.Actor
	// Deprecated and ignored: caller-selected policy, cash, liquidity, and
	// clock fields are never authoritative.
	PolicyKey          string
	PolicyVersion      int32
	InputSchemaVersion string
	AvailablePoolCash  int64
	Liquidity          *policyv1.EvalLiquidityContext
	Clock              *policyv1.EvalClockContext
}

// TransferQuotaResult reports the completed transfer and updated quota.
type TransferQuotaResult struct {
	Replayed          bool     `json:"-"`
	Transfer          Transfer `json:"transfer"`
	Quota             Quota    `json:"quota"`
	EvaluationTraceID string   `json:"evaluation_trace_id,omitempty"`
}

const transferColumns = `
	id::text, quota_id::text, from_participant_id::text, to_participant_id::text,
	transfer_fee::bigint, fee_payer, currency, amount_scale, state,
	policy_version, reason_code, created_at, completed_at`

// TransferQuota validates transfer terms, evaluates an optional policy rule,
// runs the collateral gate inside the same transaction, and moves the quota to
// the new participant while keeping the same quota id.
func TransferQuota(
	ctx context.Context,
	tx *database.Tx,
	engine *policy.Engine,
	gate CollateralGate,
	input TransferQuotaInput,
) (TransferQuotaResult, error) {
	ledgerTx, poolTx, err := poolScopes(tx)
	if err != nil {
		return TransferQuotaResult{}, err
	}
	if gate == nil {
		return TransferQuotaResult{}, fmt.Errorf("%w: collateral gate is required", ErrInvalidInput)
	}
	if engine == nil {
		return TransferQuotaResult{}, fmt.Errorf("%w: policy engine is required", ErrInvalidInput)
	}
	key, err := validateIdempotencyKey(input.IdempotencyKey)
	if err != nil {
		return TransferQuotaResult{}, err
	}
	quotaID := strings.TrimSpace(input.QuotaID)
	if err := validateUUID("quota_id", quotaID); err != nil {
		return TransferQuotaResult{}, err
	}
	toParticipantID := strings.TrimSpace(input.ToParticipantID)
	if err := validateUUID("to_participant_id", toParticipantID); err != nil {
		return TransferQuotaResult{}, err
	}
	if input.TransferFee < 0 {
		return TransferQuotaResult{}, fmt.Errorf("%w: transfer_fee must not be negative", ErrInvalidTransfer)
	}
	feePayer := strings.TrimSpace(input.FeePayer)
	switch feePayer {
	case FeePayerNone:
		if input.TransferFee != 0 {
			return TransferQuotaResult{}, fmt.Errorf(
				"%w: fee_payer %s requires zero transfer_fee", ErrInvalidTransfer, FeePayerNone,
			)
		}
	case FeePayerTransferor, FeePayerTransferee, FeePayerShared:
		if input.TransferFee == 0 {
			return TransferQuotaResult{}, fmt.Errorf(
				"%w: fee_payer %s requires a positive transfer_fee", ErrInvalidTransfer, feePayer,
			)
		}
	default:
		return TransferQuotaResult{}, fmt.Errorf("%w: invalid fee_payer %q", ErrInvalidTransfer, feePayer)
	}
	actor := normalizePolicyActor(input.Actor)

	claim, err := claimCommand(ctx, ledgerTx, ScopeTransferQuota, key, struct {
		QuotaID         string `json:"quota_id"`
		ToParticipantID string `json:"to_participant_id"`
		TransferFee     int64  `json:"transfer_fee"`
		FeePayer        string `json:"fee_payer"`
		ActorSubject    string `json:"actor_subject"`
	}{
		QuotaID:         quotaID,
		ToParticipantID: toParticipantID,
		TransferFee:     input.TransferFee,
		FeePayer:        feePayer,
		ActorSubject:    actor.Subject,
	})
	if err != nil {
		return TransferQuotaResult{}, err
	}
	if claim.Replay != nil {
		result, err := replayResult[TransferQuotaResult](claim)
		if err != nil {
			return TransferQuotaResult{}, err
		}
		result.Replayed = true
		return result, nil
	}

	poolID, err := poolIDForQuota(ctx, poolTx, quotaID)
	if err != nil {
		return TransferQuotaResult{}, err
	}
	parentPool, poolLedger, err := lockPoolForCommand(ctx, poolTx, ledgerTx, poolID)
	if err != nil {
		return TransferQuotaResult{}, err
	}
	quota, err := loadQuota(ctx, poolTx, quotaID, true)
	if err != nil {
		return TransferQuotaResult{}, err
	}
	if parentPool.Status != PoolStatusActive {
		return TransferQuotaResult{}, fmt.Errorf("%w: pool %s is %s", ErrPoolNotActive, parentPool.ID, parentPool.Status)
	}
	if quota.ParticipantID == toParticipantID {
		return TransferQuotaResult{}, fmt.Errorf(
			"%w: to_participant_id must differ from the current participant", ErrInvalidTransfer,
		)
	}
	if !CanTransitionQuotaState(quota.State, QuotaStateTransferred) {
		return TransferQuotaResult{}, fmt.Errorf(
			"%w: quota %s in state %s cannot be transferred", ErrInvalidTransition, quota.ID, quota.State,
		)
	}
	var openTransfer bool
	if err := poolTx.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM transfers
			WHERE quota_id = $1::uuid
			  AND state IN ('REQUESTED', 'COLLATERAL_VERIFIED', 'APPROVED')
		)`, quota.ID).Scan(&openTransfer); err != nil {
		return TransferQuotaResult{}, fmt.Errorf("pool: check open transfers: %w", err)
	}
	if openTransfer {
		return TransferQuotaResult{}, fmt.Errorf("%w: %s", ErrTransferInProgress, quota.ID)
	}

	evaluation, err := evaluateBoundMutation(ctx, tx, engine, actor, policy.OperationTransfer, poolLedger.OpenPeriod, parentPool, quota,
		&policyv1.EvalMutationContext{
			Operation:       policy.OperationTransfer,
			ToParticipantId: toParticipantID,
			TransferFee:     poolMoney(quota.Currency, quota.Scale, input.TransferFee),
			FeePayer:        feePayer,
		},
	)
	if err != nil {
		return TransferQuotaResult{}, err
	}
	if !evaluation.Result {
		return TransferQuotaResult{}, fmt.Errorf("%w: %s", ErrPolicyRejected, evaluation.PolicyVersion)
	}
	policyVersionLabel := evaluation.PolicyVersion
	evaluationTraceID := evaluation.TraceID

	transfer := Transfer{
		QuotaID:           quota.ID,
		FromParticipantID: quota.ParticipantID,
		ToParticipantID:   toParticipantID,
		TransferFee:       input.TransferFee,
		FeePayer:          feePayer,
		Currency:          quota.Currency,
		Scale:             quota.Scale,
		State:             TransferStateRequested,
		PolicyVersion:     policyVersionLabel,
		ReasonCode:        ReasonCodeTransfer,
	}
	err = poolTx.QueryRow(ctx, `
		INSERT INTO transfers (
			quota_id, from_participant_id, to_participant_id,
			transfer_fee, fee_payer, currency, amount_scale,
			state, policy_version, reason_code
		)
		VALUES ($1::uuid, $2::uuid, $3::uuid, $4, $5, $6, $7, 'REQUESTED', $8, $9)
		RETURNING id::text, created_at`,
		transfer.QuotaID,
		transfer.FromParticipantID,
		transfer.ToParticipantID,
		transfer.TransferFee,
		transfer.FeePayer,
		transfer.Currency,
		transfer.Scale,
		transfer.PolicyVersion,
		transfer.ReasonCode,
	).Scan(&transfer.ID, &transfer.CreatedAt)
	if err != nil {
		if isUniqueViolation(err) {
			return TransferQuotaResult{}, fmt.Errorf("%w: %s", ErrTransferInProgress, quota.ID)
		}
		return TransferQuotaResult{}, fmt.Errorf("pool: insert transfer: %w", err)
	}

	if err := gate.VerifyTransferCollateral(ctx, tx, CollateralCheckInput{
		TransferID:        transfer.ID,
		Pool:              parentPool,
		Quota:             quota,
		FromParticipantID: transfer.FromParticipantID,
		ToParticipantID:   transfer.ToParticipantID,
		TransferFee:       transfer.TransferFee,
		FeePayer:          transfer.FeePayer,
	}); err != nil {
		return TransferQuotaResult{}, fmt.Errorf("%w: %w", ErrCollateralNotVerified, err)
	}
	if err := advanceTransferState(ctx, poolTx, transfer.ID, TransferStateRequested, TransferStateCollateralVerified); err != nil {
		return TransferQuotaResult{}, err
	}
	if err := advanceTransferState(ctx, poolTx, transfer.ID, TransferStateCollateralVerified, TransferStateApproved); err != nil {
		return TransferQuotaResult{}, err
	}

	updatedQuota, err := loadQuotaRow(ctx, poolTx, `
		UPDATE quotas
		SET participant_id = $2::uuid, updated_at = now()
		WHERE id = $1::uuid
		RETURNING `+quotaColumns, quota.ID, toParticipantID)
	if err != nil {
		return TransferQuotaResult{}, fmt.Errorf("pool: update quota participant: %w", err)
	}
	var completedAt time.Time
	err = poolTx.QueryRow(ctx, `
		UPDATE transfers
		SET state = $2, completed_at = now()
		WHERE id = $1::uuid AND state = $3
		RETURNING completed_at`,
		transfer.ID, TransferStateCompleted, TransferStateApproved,
	).Scan(&completedAt)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return TransferQuotaResult{}, fmt.Errorf(
				"%w: transfer %s is not %s", ErrInvalidTransition, transfer.ID, TransferStateApproved,
			)
		}
		return TransferQuotaResult{}, fmt.Errorf("pool: complete transfer: %w", err)
	}
	transfer.State = TransferStateCompleted
	transfer.CompletedAt = &completedAt

	if err := writeBoundMutationAudit(ctx, tx, actor, AuditActionQuotaTransferred,
		"quota_transfer", transfer.ID, parentPool.ID, quota.ID,
		policyVersionLabel, evaluationTraceID, ReasonCodeTransfer); err != nil {
		return TransferQuotaResult{}, err
	}
	result := TransferQuotaResult{
		Transfer:          transfer,
		Quota:             updatedQuota,
		EvaluationTraceID: evaluationTraceID,
	}
	if err := completeCommand(ctx, ledgerTx, ScopeTransferQuota, key, statusCreated, result); err != nil {
		return TransferQuotaResult{}, err
	}
	return result, nil
}

func advanceTransferState(ctx context.Context, poolTx *database.ModuleTx, transferID, from, to string) error {
	if !CanTransitionTransferState(from, to) {
		return fmt.Errorf(
			"%w: transfer %s cannot move from %s to %s", ErrInvalidTransition, transferID, from, to,
		)
	}
	tag, err := poolTx.Exec(ctx, `
		UPDATE transfers
		SET state = $2
		WHERE id = $1::uuid AND state = $3`, transferID, to, from)
	if err != nil {
		return fmt.Errorf("pool: update transfer state: %w", err)
	}
	if tag.RowsAffected() != 1 {
		return fmt.Errorf("%w: transfer %s is not %s", ErrInvalidTransition, transferID, from)
	}
	return nil
}

// GetTransfer loads one transfer by id.
func GetTransfer(ctx context.Context, tx *database.Tx, transferID string) (Transfer, error) {
	if tx == nil {
		return Transfer{}, fmt.Errorf("%w: transaction is nil", ErrInvalidInput)
	}
	poolTx, err := tx.Scoped(database.Pool)
	if err != nil {
		return Transfer{}, err
	}
	transferID = strings.TrimSpace(transferID)
	if err := validateUUID("transfer_id", transferID); err != nil {
		return Transfer{}, err
	}
	var (
		transfer    Transfer
		completedAt sql.NullTime
	)
	err = poolTx.QueryRow(ctx, `
		SELECT `+transferColumns+`
		FROM transfers
		WHERE id = $1::uuid`, transferID).Scan(
		&transfer.ID,
		&transfer.QuotaID,
		&transfer.FromParticipantID,
		&transfer.ToParticipantID,
		&transfer.TransferFee,
		&transfer.FeePayer,
		&transfer.Currency,
		&transfer.Scale,
		&transfer.State,
		&transfer.PolicyVersion,
		&transfer.ReasonCode,
		&transfer.CreatedAt,
		&completedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Transfer{}, fmt.Errorf("%w: %s", ErrTransferNotFound, transferID)
		}
		return Transfer{}, fmt.Errorf("pool: load transfer: %w", err)
	}
	if completedAt.Valid {
		completed := completedAt.Time
		transfer.CompletedAt = &completed
	}
	return transfer, nil
}
