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
	// ScopeReplayOutboxEvent is the idempotency scope for ReplayOutboxEvent.
	ScopeReplayOutboxEvent = "runtime.replay_outbox_event"
	// ScopeCreateSimRun is the idempotency scope for CreateSimRun.
	ScopeCreateSimRun = "runtime.create_sim_run"
	// ScopeStartSimRun is the idempotency scope for StartSimRun.
	ScopeStartSimRun = "runtime.start_sim_run"
	// ScopeFinishSimRun is the idempotency scope for FinishSimRun.
	ScopeFinishSimRun = "runtime.finish_sim_run"

	// OutboxStatusPending means the event is waiting to be claimed.
	OutboxStatusPending = "PENDING"
	// OutboxStatusPublished means the event was processed.
	OutboxStatusPublished = "PUBLISHED"
	// OutboxStatusFailed means retries were exhausted.
	OutboxStatusFailed = "FAILED"

	// SimRunStatusPending means the simulation run is queued.
	SimRunStatusPending = "PENDING"
	// SimRunStatusRunning means the simulation run is executing.
	SimRunStatusRunning = "RUNNING"
	// SimRunStatusCompleted means the simulation run finished successfully.
	SimRunStatusCompleted = "COMPLETED"
	// SimRunStatusFailed means the simulation run failed.
	SimRunStatusFailed = "FAILED"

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
	// ErrOutboxEventNotFound means the outbox event does not exist.
	ErrOutboxEventNotFound = errors.New("runtime: outbox event not found")
	// ErrOutboxDedupeConflict means a dedupe key was reused with different content.
	ErrOutboxDedupeConflict = errors.New("runtime: outbox dedupe key conflict")
	// ErrOutboxNotOwned means the caller no longer owns the outbox claim.
	ErrOutboxNotOwned = errors.New("runtime: outbox event is not owned by caller")
	// ErrLeaseNotHeld means the caller does not hold an active lease.
	ErrLeaseNotHeld = errors.New("runtime: lease not held by owner")
	// ErrSimRunNotFound means the simulation run does not exist.
	ErrSimRunNotFound = errors.New("runtime: sim run not found")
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

// OutboxEvent is one transactional outbox row.
type OutboxEvent struct {
	Replayed      bool            `json:"-"`
	ID            int64           `json:"id"`
	EventID       string          `json:"event_id"`
	AggregateType string          `json:"aggregate_type"`
	AggregateID   string          `json:"aggregate_id"`
	EventType     string          `json:"event_type"`
	DedupeKey     string          `json:"dedupe_key"`
	Payload       json.RawMessage `json:"payload"`
	Status        string          `json:"status"`
	Attempts      int32           `json:"attempts"`
	AvailableAt   time.Time       `json:"available_at"`
	ClaimedBy     string          `json:"claimed_by,omitempty"`
	ClaimedUntil  *time.Time      `json:"claimed_until,omitempty"`
	LastAttemptAt *time.Time      `json:"last_attempt_at,omitempty"`
	PublishedAt   *time.Time      `json:"published_at,omitempty"`
	LastError     string          `json:"last_error,omitempty"`
	CreatedAt     time.Time       `json:"created_at"`
}

// OutboxEventInput writes one outbox row in a caller-owned transaction.
type OutboxEventInput struct {
	AggregateType string
	AggregateID   string
	EventType     string
	DedupeKey     string
	Payload       json.RawMessage
	AvailableAt   *time.Time
}

// ClaimOutboxInput controls one outbox claim batch.
type ClaimOutboxInput struct {
	Owner    string
	Limit    int32
	LeaseTTL time.Duration
}

// CompleteOutboxInput marks a claimed outbox event published.
type CompleteOutboxInput struct {
	EventID string
	Owner   string
}

// FailOutboxInput records an outbox failure and schedules a retry or terminal failure.
type FailOutboxInput struct {
	EventID     string
	Owner       string
	Error       string
	RetryDelay  time.Duration
	MaxAttempts int32
}

// ReplayOutboxInput requeues an outbox event with caller-owned idempotency.
type ReplayOutboxInput struct {
	IdempotencyKey string
	EventID        string
}

// Lease is one persisted runtime lease.
type Lease struct {
	LeaseKey  string    `json:"lease_key"`
	Owner     string    `json:"owner"`
	ExpiresAt time.Time `json:"expires_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// LeaseInput acquires or renews a runtime lease.
type LeaseInput struct {
	LeaseKey string
	Owner    string
	TTL      time.Duration
}

// LeaseRef identifies a lease owner for release.
type LeaseRef struct {
	LeaseKey string
	Owner    string
}

// SimRun is one persisted simulation run record.
type SimRun struct {
	Replayed        bool            `json:"-"`
	ID              string          `json:"id"`
	Name            string          `json:"name"`
	Seed            int64           `json:"seed"`
	Scenario        string          `json:"scenario"`
	Status          string          `json:"status"`
	ClockAt         *time.Time      `json:"clock_at,omitempty"`
	InvariantReport json.RawMessage `json:"invariant_report,omitempty"`
	StartedAt       *time.Time      `json:"started_at,omitempty"`
	FinishedAt      *time.Time      `json:"finished_at,omitempty"`
	CreatedAt       time.Time       `json:"created_at"`
	UpdatedAt       time.Time       `json:"updated_at"`
}

// CreateSimRunInput queues one simulation run.
type CreateSimRunInput struct {
	IdempotencyKey string
	Name           string
	Seed           int64
	Scenario       string
}

// StartSimRunInput moves a queued simulation run to RUNNING.
type StartSimRunInput struct {
	IdempotencyKey string
	SimRunID       string
	ClockAt        *time.Time
}

// FinishSimRunInput finishes a running simulation run.
type FinishSimRunInput struct {
	IdempotencyKey  string
	SimRunID        string
	Status          string
	InvariantReport json.RawMessage
	ClockAt         *time.Time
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
