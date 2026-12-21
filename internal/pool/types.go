package pool

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"regexp"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/ugurkorkmaz/tranche/internal/database"
	"github.com/ugurkorkmaz/tranche/internal/ledger"
)

const (
	// ScopeCreatePool is the idempotency scope for CreatePool.
	ScopeCreatePool = "pool.create_pool"
	// ScopeActivatePool is the idempotency scope for ActivatePool.
	ScopeActivatePool = "pool.activate_pool"
	// ScopeClosePool is the idempotency scope for ClosePool.
	ScopeClosePool = "pool.close_pool"
	// ScopeCreateQuota is the idempotency scope for CreateQuota.
	ScopeCreateQuota = "pool.create_quota"

	statusCreated = 201
)

var (
	// ErrInvalidInput means a command field is missing or malformed.
	ErrInvalidInput = errors.New("pool: invalid input")
	// ErrPoolNotFound means the requested pool does not exist.
	ErrPoolNotFound = errors.New("pool: pool not found")
	// ErrPoolExists means the pool code is already in use.
	ErrPoolExists = errors.New("pool: pool already exists")
	// ErrPoolNotActive means the pool is not active for quota creation.
	ErrPoolNotActive = errors.New("pool: pool is not active")
	// ErrQuotaNotFound means the requested quota does not exist.
	ErrQuotaNotFound = errors.New("pool: quota not found")
	// ErrQuotaExists means the quota number already exists in the pool.
	ErrQuotaExists = errors.New("pool: quota already exists")
	// ErrInvalidTransition means a pool or quota status change is not allowed.
	ErrInvalidTransition = errors.New("pool: invalid state transition")
	// ErrInvalidQuotaSchedule means the amount/tranche plan cannot be scheduled.
	ErrInvalidQuotaSchedule = errors.New("pool: invalid quota schedule")
)

var (
	uuidPattern   = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)
	dateLayout    = "2006-01-02"
	validStrategy = map[string]bool{
		DeliveryStrategyLottery:     true,
		DeliveryStrategySequential:  true,
		DeliveryStrategyAccelerated: true,
		DeliveryStrategySplit:       true,
		DeliveryStrategyRevised:     true,
	}
)

// Pool is one savings pool header.
type Pool struct {
	Replayed         bool      `json:"-"`
	ID               string    `json:"id"`
	Code             string    `json:"code"`
	Name             string    `json:"name"`
	Currency         string    `json:"currency"`
	Scale            int32     `json:"scale"`
	DeliveryStrategy string    `json:"delivery_strategy"`
	Status           string    `json:"status"`
	BranchID         string    `json:"branch_id,omitempty"`
	PolicyVersion    string    `json:"policy_version"`
	StartsOn         string    `json:"starts_on,omitempty"`
	EndsOn           string    `json:"ends_on,omitempty"`
	CreatedAt        time.Time `json:"created_at"`
	UpdatedAt        time.Time `json:"updated_at"`
}

// Quota is one participant quota inside a pool.
type Quota struct {
	Replayed              bool      `json:"-"`
	ID                    string    `json:"id"`
	PoolID                string    `json:"pool_id"`
	QuotaNo               string    `json:"quota_no"`
	ParticipantID         string    `json:"participant_id"`
	State                 string    `json:"state"`
	TargetAmount          int64     `json:"target_amount"`
	PaidAmount            int64     `json:"paid_amount"`
	InstallmentAmount     int64     `json:"installment_amount"`
	Currency              string    `json:"currency"`
	Scale                 int32     `json:"scale"`
	InstallmentCount      int32     `json:"installment_count"`
	TargetPeriod          int32     `json:"target_period"`
	DeliveryStrategy      string    `json:"delivery_strategy"`
	BranchID              string    `json:"branch_id,omitempty"`
	PolicyVersion         string    `json:"policy_version"`
	ParticipationFeeFixed int64     `json:"participation_fee_fixed"`
	ParticipationFeeBps   int32     `json:"participation_fee_bps"`
	ParticipationFeeTotal int64     `json:"participation_fee_total"`
	FeePaidAmount         int64     `json:"fee_paid_amount"`
	CreatedAt             time.Time `json:"created_at"`
	UpdatedAt             time.Time `json:"updated_at"`
}

// Schedule is one planned quota installment.
type Schedule struct {
	ID        string     `json:"id"`
	QuotaID   string     `json:"quota_id"`
	PeriodNo  int32      `json:"period_no"`
	DueOn     string     `json:"due_on"`
	Amount    int64      `json:"amount"`
	FeeAmount int64      `json:"fee_amount"`
	Currency  string     `json:"currency"`
	Scale     int32      `json:"scale"`
	Status    string     `json:"status"`
	PaidAt    *time.Time `json:"paid_at,omitempty"`
	CreatedAt time.Time  `json:"created_at"`
	UpdatedAt time.Time  `json:"updated_at"`
}

// CreatePoolInput creates a draft pool.
type CreatePoolInput struct {
	IdempotencyKey   string
	Code             string
	Name             string
	Currency         string
	Scale            int32
	DeliveryStrategy string
	BranchID         string
	PolicyVersion    string
	StartsOn         string
	EndsOn           string
}

// PoolActionInput is the input for activating or closing a pool.
type PoolActionInput struct {
	IdempotencyKey string
	PoolID         string
}

// CreateQuotaInput creates a pending quota and its installment schedule.
type CreateQuotaInput struct {
	IdempotencyKey        string
	PoolID                string
	QuotaNo               string
	ParticipantID         string
	TargetAmount          int64
	InstallmentAmount     int64
	InstallmentCount      int32
	TargetPeriod          int32
	DeliveryStrategy      string
	BranchID              string
	PolicyVersion         string
	ParticipationFeeFixed int64
	ParticipationFeeBps   int32
}

func validateIdempotencyKey(key string) (string, error) {
	key = strings.TrimSpace(key)
	if key == "" {
		return "", fmt.Errorf("%w: idempotency_key is required", ErrInvalidInput)
	}
	return key, nil
}

func validateCurrencyScale(currency string, scale int32) error {
	if err := (ledger.Money{Currency: currency, Scale: scale}).Validate(); err != nil {
		return fmt.Errorf("%w: %v", ErrInvalidInput, err)
	}
	return nil
}

func validateStrategy(strategy string) error {
	if !validStrategy[strategy] {
		return fmt.Errorf("%w: delivery strategy %q", ErrInvalidInput, strategy)
	}
	return nil
}

func validateUUID(field, value string) error {
	if !uuidPattern.MatchString(value) {
		return fmt.Errorf("%w: %s must be a UUID", ErrInvalidInput, field)
	}
	return nil
}

func parseOptionalDate(field, value string) (string, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return "", nil
	}
	if _, err := time.Parse(dateLayout, value); err != nil {
		return "", fmt.Errorf("%w: %s must use YYYY-MM-DD", ErrInvalidInput, field)
	}
	return value, nil
}

func validateQuotaAmounts(input CreateQuotaInput) error {
	if input.TargetAmount <= 0 {
		return fmt.Errorf("%w: target_amount must be positive", ErrInvalidInput)
	}
	if input.InstallmentAmount <= 0 {
		return fmt.Errorf("%w: installment_amount must be positive", ErrInvalidInput)
	}
	if input.InstallmentCount <= 0 {
		return fmt.Errorf("%w: installment_count must be positive", ErrInvalidInput)
	}
	if input.TargetPeriod <= 0 {
		return fmt.Errorf("%w: target_period must be positive", ErrInvalidInput)
	}
	count := int64(input.InstallmentCount)
	if input.InstallmentAmount > math.MaxInt64/count {
		return fmt.Errorf("%w: installment total overflows int64", ErrInvalidQuotaSchedule)
	}
	if input.InstallmentAmount*count != input.TargetAmount {
		return fmt.Errorf(
			"%w: installment_amount %d x %d does not equal target_amount %d",
			ErrInvalidQuotaSchedule, input.InstallmentAmount, input.InstallmentCount, input.TargetAmount,
		)
	}
	return nil
}

func poolScopes(tx *database.Tx) (*database.ModuleTx, *database.ModuleTx, error) {
	if tx == nil {
		return nil, nil, fmt.Errorf("%w: transaction is nil", ErrInvalidInput)
	}
	ledgerTx, err := tx.Scoped(database.Ledger)
	if err != nil {
		return nil, nil, err
	}
	poolTx, err := tx.Scoped(database.Pool)
	if err != nil {
		return nil, nil, err
	}
	return ledgerTx, poolTx, nil
}

func claimCommand(ctx context.Context, ledgerTx *database.ModuleTx, scope, key string, hashInput any) (ledger.IdempotencyClaim, error) {
	raw, err := json.Marshal(hashInput)
	if err != nil {
		return ledger.IdempotencyClaim{}, fmt.Errorf("pool: hash request: %w", err)
	}
	sum := sha256.Sum256(raw)
	claim, err := ledger.ClaimIdempotency(ctx, ledgerTx, scope, key, sum[:])
	if err != nil {
		return ledger.IdempotencyClaim{}, fmt.Errorf("pool: claim %s: %w", scope, err)
	}
	return claim, nil
}

func completeCommand(ctx context.Context, ledgerTx *database.ModuleTx, scope, key string, status int, value any) error {
	body, err := json.Marshal(value)
	if err != nil {
		return fmt.Errorf("pool: encode idempotent response: %w", err)
	}
	if err := ledger.CompleteIdempotency(ctx, ledgerTx, scope, key, status, body); err != nil {
		return fmt.Errorf("pool: complete %s: %w", scope, err)
	}
	return nil
}

func replayResult[T any](claim ledger.IdempotencyClaim) (T, error) {
	var result T
	if err := json.Unmarshal(claim.Replay.Body, &result); err != nil {
		return result, fmt.Errorf("pool: decode idempotent response: %w", err)
	}
	return result, nil
}

func isUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}
