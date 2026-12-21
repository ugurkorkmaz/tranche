package runtime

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
	// ScopeAdvanceVirtualClock is the idempotency scope for AdvanceVirtualClock.
	ScopeAdvanceVirtualClock = "runtime.advance_virtual_clock"
	// ScopeCreateBranch is the idempotency scope for CreateBranch.
	ScopeCreateBranch = "runtime.create_branch"
	// ScopeTransitionState is the idempotency scope for TransitionState.
	ScopeTransitionState = "runtime.transition_state"

	statusOK      = 200
	statusCreated = 201
)

var (
	// ErrInvalidInput means a runtime command field is missing or malformed.
	ErrInvalidInput = errors.New("runtime: invalid input")
	// ErrBranchExists means the branch code is already in use.
	ErrBranchExists = errors.New("runtime: branch already exists")
	// ErrBranchNotFound means the requested branch does not exist.
	ErrBranchNotFound = errors.New("runtime: branch not found")
	// ErrInvalidTransition means a state machine transition is not allowed.
	ErrInvalidTransition = errors.New("runtime: invalid state transition")
	// ErrStateNotFound means no current state exists for an entity.
	ErrStateNotFound = errors.New("runtime: entity state not found")
)

var uuidPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// VirtualClock is the persisted demo/runtime clock.
type VirtualClock struct {
	Replayed  bool      `json:"-"`
	NowAt     time.Time `json:"now_at"`
	Tick      int64     `json:"tick"`
	UpdatedAt time.Time `json:"updated_at"`
}

// AdvanceClockInput advances the virtual clock by a positive duration.
type AdvanceClockInput struct {
	IdempotencyKey string
	AdvanceBy      time.Duration
}

// Branch is one branch reference row.
type Branch struct {
	Replayed  bool      `json:"-"`
	ID        string    `json:"id"`
	Code      string    `json:"code"`
	Name      string    `json:"name"`
	Active    bool      `json:"active"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// CreateBranchInput creates a branch reference.
type CreateBranchInput struct {
	IdempotencyKey string
	Code           string
	Name           string
}

// AuditLog is one immutable audit entry written by the runtime module.
type AuditLog struct {
	ID            int64           `json:"id"`
	ActorRef      string          `json:"actor_ref"`
	Action        string          `json:"action"`
	EntityType    string          `json:"entity_type"`
	EntityID      string          `json:"entity_id,omitempty"`
	PolicyVersion string          `json:"policy_version,omitempty"`
	ReasonCode    string          `json:"reason_code,omitempty"`
	Metadata      json.RawMessage `json:"metadata"`
	CreatedAt     time.Time       `json:"created_at"`
}

// AuditLogInput appends one audit entry in a caller-owned transaction.
type AuditLogInput struct {
	ActorRef      string
	Action        string
	EntityType    string
	EntityID      string
	PolicyVersion string
	ReasonCode    string
	Metadata      json.RawMessage
}

// EntityState is the current persisted state for one state-machine entity.
type EntityState struct {
	MachineKey    string    `json:"machine_key"`
	EntityID      string    `json:"entity_id"`
	State         string    `json:"state"`
	PolicyVersion string    `json:"policy_version,omitempty"`
	ReasonCode    string    `json:"reason_code,omitempty"`
	UpdatedAt     time.Time `json:"updated_at"`
}

// StateTransition is one immutable state machine history row.
type StateTransition struct {
	Replayed      bool            `json:"-"`
	ID            int64           `json:"id"`
	MachineKey    string          `json:"machine_key"`
	EntityID      string          `json:"entity_id"`
	FromState     string          `json:"from_state"`
	ToState       string          `json:"to_state"`
	PolicyVersion string          `json:"policy_version,omitempty"`
	ReasonCode    string          `json:"reason_code,omitempty"`
	Metadata      json.RawMessage `json:"metadata"`
	CreatedAt     time.Time       `json:"created_at"`
}

// StateTransitionInput applies one expected-state transition.
type StateTransitionInput struct {
	IdempotencyKey string
	MachineKey     string
	EntityID       string
	FromState      string
	ToState        string
	PolicyVersion  string
	ReasonCode     string
	Metadata       json.RawMessage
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

func normalizeMetadata(raw json.RawMessage) (json.RawMessage, error) {
	if len(raw) == 0 {
		return json.RawMessage(`{}`), nil
	}
	if !json.Valid(raw) {
		return nil, fmt.Errorf("%w: metadata must be valid JSON", ErrInvalidInput)
	}
	return raw, nil
}

func runtimeScopes(tx *database.Tx) (*database.ModuleTx, *database.ModuleTx, error) {
	if tx == nil {
		return nil, nil, fmt.Errorf("%w: transaction is nil", ErrInvalidInput)
	}
	ledgerTx, err := tx.Scoped(database.Ledger)
	if err != nil {
		return nil, nil, err
	}
	runtimeTx, err := tx.Scoped(database.Runtime)
	if err != nil {
		return nil, nil, err
	}
	return ledgerTx, runtimeTx, nil
}

func runtimeReadScope(tx *database.Tx) (*database.ModuleTx, error) {
	if tx == nil {
		return nil, fmt.Errorf("%w: transaction is nil", ErrInvalidInput)
	}
	runtimeTx, err := tx.Scoped(database.Runtime)
	if err != nil {
		return nil, err
	}
	return runtimeTx, nil
}

func claimCommand(ctx context.Context, ledgerTx *database.ModuleTx, scope, key string, hashInput any) (ledger.IdempotencyClaim, error) {
	raw, err := json.Marshal(hashInput)
	if err != nil {
		return ledger.IdempotencyClaim{}, fmt.Errorf("runtime: hash request: %w", err)
	}
	sum := sha256.Sum256(raw)
	claim, err := ledger.ClaimIdempotency(ctx, ledgerTx, scope, key, sum[:])
	if err != nil {
		return ledger.IdempotencyClaim{}, fmt.Errorf("runtime: claim %s: %w", scope, err)
	}
	return claim, nil
}

func completeCommand(ctx context.Context, ledgerTx *database.ModuleTx, scope, key string, status int, value any) error {
	body, err := json.Marshal(value)
	if err != nil {
		return fmt.Errorf("runtime: encode idempotent response: %w", err)
	}
	if err := ledger.CompleteIdempotency(ctx, ledgerTx, scope, key, status, body); err != nil {
		return fmt.Errorf("runtime: complete %s: %w", scope, err)
	}
	return nil
}

func replayResult[T any](claim ledger.IdempotencyClaim) (T, error) {
	var result T
	if err := json.Unmarshal(claim.Replay.Body, &result); err != nil {
		return result, fmt.Errorf("runtime: decode idempotent response: %w", err)
	}
	return result, nil
}

func isUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}
