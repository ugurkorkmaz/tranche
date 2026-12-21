package collateral

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/ugurkorkmaz/tranche/internal/database"
	"github.com/ugurkorkmaz/tranche/internal/ledger"
)

const (
	// ScopeCreateCollateral is the idempotency scope for CreateCollateral.
	ScopeCreateCollateral = "collateral.create_collateral"
	// ScopeRecordValuation is the idempotency scope for RecordValuation.
	ScopeRecordValuation = "collateral.record_valuation"
	// ScopeCreateLien is the idempotency scope for CreateLien.
	ScopeCreateLien = "collateral.create_lien"
	// ScopeReleaseLien is the idempotency scope for ReleaseLien.
	ScopeReleaseLien = "collateral.release_lien"
	// ScopeReleaseCollateral is the idempotency scope for ReleaseCollateral.
	ScopeReleaseCollateral = "collateral.release_collateral"
	// ScopeOpenDefault is the idempotency scope for OpenDefault.
	ScopeOpenDefault = "collateral.open_default"
	// ScopeRecordDefaultAction is the idempotency scope for RecordDefaultAction.
	ScopeRecordDefaultAction = "collateral.record_default_action"

	// ReasonCodeCollateralDefault is the default reason code for opening a default.
	ReasonCodeCollateralDefault = "COLLATERAL_DEFAULT"
	// ReasonCodeDefaultEscalation is the default reason code for escalation actions.
	ReasonCodeDefaultEscalation = "DEFAULT_ESCALATION"
	// ReasonCodeEnforcement is the reason code for enforcement actions.
	ReasonCodeEnforcement = "ENFORCEMENT"
	// ReasonCodeLiquidated is the reason code for liquidation actions.
	ReasonCodeLiquidated = "LIQUIDATED"
	// ReasonCodeSettled is the reason code for resolution actions.
	ReasonCodeSettled = "SETTLED"

	statusOK      = 200
	statusCreated = 201
)

var (
	// ErrInvalidInput means a collateral command field is missing or malformed.
	ErrInvalidInput = errors.New("collateral: invalid input")
	// ErrCollateralNotFound means the requested collateral does not exist.
	ErrCollateralNotFound = errors.New("collateral: not found")
	// ErrLienNotFound means the requested lien does not exist.
	ErrLienNotFound = errors.New("collateral: lien not found")
	// ErrInvalidTransition means a collateral or lien state change is not allowed.
	ErrInvalidTransition = errors.New("collateral: invalid state transition")
	// ErrLienExceedsValue means active liens would exceed the appraised value.
	ErrLienExceedsValue = errors.New("collateral: active liens exceed appraised value")
	// ErrLienPriorityExists means an active lien with the priority already exists.
	ErrLienPriorityExists = errors.New("collateral: active lien priority already exists")
	// ErrActiveLiens means collateral cannot be released while liens are active.
	ErrActiveLiens = errors.New("collateral: active liens remain")
	// ErrDefaultNotFound means the requested default does not exist.
	ErrDefaultNotFound = errors.New("collateral: default not found")
	// ErrDefaultInProgress means the quota already has an unresolved default.
	ErrDefaultInProgress = errors.New("collateral: default already in progress")
	// ErrInvalidAction means a default action type or field is not valid.
	ErrInvalidAction = errors.New("collateral: invalid default action")
	// ErrCollateralRequired means required pledged lien coverage is missing.
	ErrCollateralRequired = errors.New("collateral: required collateral is missing")
	// ErrCollateralBlocked means collateral or defaults block the operation.
	ErrCollateralBlocked = errors.New("collateral: collateral must be released or settled")
)

var uuidPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// Collateral is one collateral record.
type Collateral struct {
	Replayed       bool      `json:"-"`
	ID             string    `json:"id"`
	QuotaID        string    `json:"quota_id"`
	ParticipantID  string    `json:"participant_id"`
	CollateralType string    `json:"collateral_type"`
	Description    string    `json:"description,omitempty"`
	AppraisedValue int64     `json:"appraised_value"`
	Currency       string    `json:"currency"`
	Scale          int32     `json:"scale"`
	State          string    `json:"state"`
	PolicyVersion  string    `json:"policy_version"`
	BranchID       string    `json:"branch_id,omitempty"`
	CreatedAt      time.Time `json:"created_at"`
	UpdatedAt      time.Time `json:"updated_at"`
}

// CollateralValuation is one immutable valuation row.
type CollateralValuation struct {
	Replayed       bool      `json:"-"`
	ID             string    `json:"id"`
	CollateralID   string    `json:"collateral_id"`
	AppraisedValue int64     `json:"appraised_value"`
	Currency       string    `json:"currency"`
	Scale          int32     `json:"scale"`
	Source         string    `json:"source"`
	ValuedAt       time.Time `json:"valued_at"`
	CreatedAt      time.Time `json:"created_at"`
}

// GetCollateralResult contains a collateral and its valuation history.
type GetCollateralResult struct {
	Collateral Collateral            `json:"collateral"`
	Valuations []CollateralValuation `json:"valuations"`
}

// Lien is one pool lien against a collateral.
type Lien struct {
	Replayed     bool       `json:"-"`
	ID           string     `json:"id"`
	CollateralID string     `json:"collateral_id"`
	PoolID       string     `json:"pool_id"`
	Priority     int32      `json:"priority"`
	Amount       int64      `json:"amount"`
	Currency     string     `json:"currency"`
	Scale        int32      `json:"scale"`
	Status       string     `json:"status"`
	CreatedAt    time.Time  `json:"created_at"`
	ReleasedAt   *time.Time `json:"released_at,omitempty"`
}

// CreateCollateralInput creates a collateral record.
type CreateCollateralInput struct {
	IdempotencyKey string
	QuotaID        string
	ParticipantID  string
	CollateralType string
	Description    string
	Currency       string
	Scale          int32
	AppraisedValue int64
	PolicyVersion  string
	BranchID       string
}

// RecordValuationInput appends a valuation and updates the collateral value.
type RecordValuationInput struct {
	IdempotencyKey string
	CollateralID   string
	Currency       string
	Scale          int32
	AppraisedValue int64
	Source         string
	ValuedAt       time.Time
}

// CreateLienInput creates an active lien against pledged collateral.
type CreateLienInput struct {
	IdempotencyKey string
	CollateralID   string
	PoolID         string
	Priority       int32
	Amount         int64
}

// ReleaseLienInput releases one active lien.
type ReleaseLienInput struct {
	IdempotencyKey string
	LienID         string
}

// ReleaseCollateralInput releases pledged collateral when no active liens remain.
type ReleaseCollateralInput struct {
	IdempotencyKey string
	CollateralID   string
}

// Default is one collateral default record with its action trail.
type Default struct {
	Replayed      bool            `json:"-"`
	ID            string          `json:"id"`
	QuotaID       string          `json:"quota_id"`
	CollateralID  string          `json:"collateral_id,omitempty"`
	State         string          `json:"state"`
	MissedAmount  int64           `json:"missed_amount"`
	Currency      string          `json:"currency"`
	Scale         int32           `json:"scale"`
	PolicyVersion string          `json:"policy_version"`
	ReasonCode    string          `json:"reason_code"`
	OpenedAt      time.Time       `json:"opened_at"`
	ResolvedAt    *time.Time      `json:"resolved_at,omitempty"`
	CreatedAt     time.Time       `json:"created_at"`
	UpdatedAt     time.Time       `json:"updated_at"`
	Actions       []DefaultAction `json:"actions"`
}

// DefaultAction is one audited default escalation step.
type DefaultAction struct {
	Replayed      bool       `json:"-"`
	ID            string     `json:"id"`
	DefaultID     string     `json:"default_id"`
	ActionType    string     `json:"action_type"`
	Status        string     `json:"status"`
	Note          string     `json:"note,omitempty"`
	ActorRef      string     `json:"actor_ref"`
	PolicyVersion string     `json:"policy_version"`
	ReasonCode    string     `json:"reason_code"`
	CreatedAt     time.Time  `json:"created_at"`
	PerformedAt   *time.Time `json:"performed_at,omitempty"`
}

// OpenDefaultInput opens one default for a quota.
type OpenDefaultInput struct {
	IdempotencyKey string
	QuotaID        string
	CollateralID   string
	Currency       string
	Scale          int32
	MissedAmount   int64
	PolicyVersion  string
	ReasonCode     string
}

// RecordDefaultActionInput records one audited default action.
type RecordDefaultActionInput struct {
	IdempotencyKey string
	DefaultID      string
	ActionType     string
	Note           string
	ActorRef       string
	PolicyVersion  string
	ReasonCode     string
	PerformedAt    *time.Time
}

func validateIdempotencyKey(key string) (string, error) {
	key = strings.TrimSpace(key)
	if key == "" {
		return "", fmt.Errorf("%w: idempotency_key is required", ErrInvalidInput)
	}
	return key, nil
}

func validateUUID(field, value string) error {
	if !uuidPattern.MatchString(value) {
		return fmt.Errorf("%w: %s must be a UUID", ErrInvalidInput, field)
	}
	return nil
}

func validateMoney(field, currency string, scale int32, amount int64, allowZero bool) error {
	if err := (ledger.Money{Currency: currency, Amount: amount, Scale: scale}).Validate(); err != nil {
		return fmt.Errorf("%w: %s: %v", ErrInvalidInput, field, err)
	}
	if !allowZero && amount == 0 {
		return fmt.Errorf("%w: %s must be positive", ErrInvalidInput, field)
	}
	return nil
}

func collateralScopes(tx *database.Tx) (*database.ModuleTx, *database.ModuleTx, error) {
	if tx == nil {
		return nil, nil, fmt.Errorf("%w: transaction is nil", ErrInvalidInput)
	}
	ledgerTx, err := tx.Scoped(database.Ledger)
	if err != nil {
		return nil, nil, err
	}
	collateralTx, err := tx.Scoped(database.Collateral)
	if err != nil {
		return nil, nil, err
	}
	return ledgerTx, collateralTx, nil
}

func collateralReadScope(tx *database.Tx) (*database.ModuleTx, error) {
	if tx == nil {
		return nil, fmt.Errorf("%w: transaction is nil", ErrInvalidInput)
	}
	collateralTx, err := tx.Scoped(database.Collateral)
	if err != nil {
		return nil, err
	}
	return collateralTx, nil
}

func claimCommand(ctx context.Context, ledgerTx *database.ModuleTx, scope, key string, hashInput any) (ledger.IdempotencyClaim, error) {
	raw, err := json.Marshal(hashInput)
	if err != nil {
		return ledger.IdempotencyClaim{}, fmt.Errorf("collateral: hash request: %w", err)
	}
	sum := sha256.Sum256(raw)
	claim, err := ledger.ClaimIdempotency(ctx, ledgerTx, scope, key, sum[:])
	if err != nil {
		return ledger.IdempotencyClaim{}, fmt.Errorf("collateral: claim %s: %w", scope, err)
	}
	return claim, nil
}

func completeCommand(ctx context.Context, ledgerTx *database.ModuleTx, scope, key string, status int, value any) error {
	body, err := json.Marshal(value)
	if err != nil {
		return fmt.Errorf("collateral: encode idempotent response: %w", err)
	}
	if err := ledger.CompleteIdempotency(ctx, ledgerTx, scope, key, status, body); err != nil {
		return fmt.Errorf("collateral: complete %s: %w", scope, err)
	}
	return nil
}

func replayResult[T any](claim ledger.IdempotencyClaim) (T, error) {
	var result T
	if err := json.Unmarshal(claim.Replay.Body, &result); err != nil {
		return result, fmt.Errorf("collateral: decode idempotent response: %w", err)
	}
	return result, nil
}

func isUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}
