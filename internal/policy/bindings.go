package policy

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"google.golang.org/protobuf/proto"

	policyv1 "github.com/ugurkorkmaz/tranche/internal/contracts/policy/v1"
	"github.com/ugurkorkmaz/tranche/internal/database"
	runtimepkg "github.com/ugurkorkmaz/tranche/internal/runtime"
)

const (
	// ScopeSetPolicyBinding is the idempotency scope for SetPolicyBinding.
	ScopeSetPolicyBinding = "policy.set_binding"

	// OperationAllocation guards ordinary and accelerated quota allocations.
	OperationAllocation = "ALLOCATION"
	// OperationRevision guards immutable quota revisions.
	OperationRevision = "REVISION"
	// OperationTransfer guards quota transfers.
	OperationTransfer = "TRANSFER"

	// AuditActionPolicyBindingSet is the audit action for binding create/rebind.
	AuditActionPolicyBindingSet = "POLICY_BINDING_SET"
)

var (
	// ErrBindingNotFound means no binding exists for the pool operation.
	ErrBindingNotFound = errors.New("policy: policy binding not found")
	// ErrBindingPoolNotFound means the bound pool does not exist.
	ErrBindingPoolNotFound = errors.New("policy: binding pool not found")
	// ErrPolicyVersionNotBindable means the version is not ACTIVE and signed.
	ErrPolicyVersionNotBindable = errors.New("policy: policy version is not bindable")
	// ErrInvalidOperation means the binding operation is not ALLOCATION, REVISION, or TRANSFER.
	ErrInvalidOperation = errors.New("policy: invalid binding operation")
	// ErrPolicyContextUnavailable means a bound policy needs context the server cannot source authoritatively.
	ErrPolicyContextUnavailable = errors.New("policy: required bound policy context is unavailable")

	bindingUUIDPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)
)

const bindingColumns = `
	pool_id::text, operation, policy_version_id::text, bound_by, created_at, updated_at`

// PolicyBinding pins one exact policy version to a pool operation.
type PolicyBinding struct {
	Replayed        bool      `json:"-"`
	PoolID          string    `json:"pool_id"`
	Operation       string    `json:"operation"`
	PolicyVersionID string    `json:"policy_version_id"`
	BoundBy         string    `json:"bound_by"`
	CreatedAt       time.Time `json:"created_at"`
	UpdatedAt       time.Time `json:"updated_at"`
}

// SetPolicyBindingInput creates or rebinds one pool operation policy.
type SetPolicyBindingInput struct {
	IdempotencyKey  string
	PoolID          string
	Operation       string
	PolicyVersionID string
	BoundBy         string
}

// ListPolicyBindingsInput filters bindings. Empty fields match every row.
type ListPolicyBindingsInput struct {
	PoolID    string
	Operation string
}

// Actor is the server-derived caller identity exposed to v2 policy contexts.
type Actor struct {
	Subject       string
	Roles         []string
	ParticipantID string
}

// BoundPolicyEvalInput evaluates the policy pinned for one pool operation.
type BoundPolicyEvalInput struct {
	PoolID             string
	Operation          string
	InputSchemaVersion string
	Context            *policyv1.EvalContext
	Actor              Actor
}

// SetPolicyBinding creates or updates the binding for (pool_id, operation),
// writes an audit row in the same transaction, and stores the idempotent
// response. Only an ACTIVE policy version with a signed snapshot can be bound.
func SetPolicyBinding(ctx context.Context, tx *database.Tx, input SetPolicyBindingInput) (PolicyBinding, error) {
	ledgerTx, policyTx, err := policyScopes(tx)
	if err != nil {
		return PolicyBinding{}, err
	}
	key, err := validateIdempotencyKey(input.IdempotencyKey)
	if err != nil {
		return PolicyBinding{}, err
	}
	poolID := strings.TrimSpace(input.PoolID)
	if err := validateBindingUUID("pool_id", poolID); err != nil {
		return PolicyBinding{}, err
	}
	operation, err := normalizeBindingOperation(input.Operation)
	if err != nil {
		return PolicyBinding{}, err
	}
	versionID := strings.TrimSpace(input.PolicyVersionID)
	if err := validateBindingUUID("policy_version_id", versionID); err != nil {
		return PolicyBinding{}, err
	}
	boundBy := strings.TrimSpace(input.BoundBy)
	if boundBy == "" {
		return PolicyBinding{}, fmt.Errorf("%w: bound_by is required", ErrInvalidInput)
	}

	claim, err := claimCommand(ctx, ledgerTx, ScopeSetPolicyBinding, key, struct {
		PoolID          string `json:"pool_id"`
		Operation       string `json:"operation"`
		PolicyVersionID string `json:"policy_version_id"`
		BoundBy         string `json:"bound_by"`
	}{PoolID: poolID, Operation: operation, PolicyVersionID: versionID, BoundBy: boundBy})
	if err != nil {
		return PolicyBinding{}, err
	}
	if claim.Replay != nil {
		result, err := replayResult[PolicyBinding](claim)
		if err != nil {
			return PolicyBinding{}, err
		}
		result.Replayed = true
		return result, nil
	}

	poolTx, err := tx.Scoped(database.Pool)
	if err != nil {
		return PolicyBinding{}, err
	}
	var poolExists bool
	if err := poolTx.QueryRow(ctx, `
		SELECT EXISTS (SELECT 1 FROM pools WHERE id = $1::uuid)`, poolID).Scan(&poolExists); err != nil {
		return PolicyBinding{}, fmt.Errorf("policy: check binding pool: %w", err)
	}
	if !poolExists {
		return PolicyBinding{}, fmt.Errorf("%w: %s", ErrBindingPoolNotFound, poolID)
	}

	var versionStatus, policyStatus, inputSchema string
	var hasSnapshot bool
	err = policyTx.QueryRow(ctx, `
		SELECT pv.status, p.status, pv.input_schema_version,
		       EXISTS (
		         SELECT 1 FROM policy_snapshots s WHERE s.policy_version_id = pv.id
		       )
		FROM policy_versions pv
		JOIN policies p ON p.id = pv.policy_id
		WHERE pv.id = $1::uuid`, versionID).Scan(
		&versionStatus, &policyStatus, &inputSchema, &hasSnapshot,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return PolicyBinding{}, fmt.Errorf("%w: %s", ErrPolicyVersionNotFound, versionID)
		}
		return PolicyBinding{}, fmt.Errorf("policy: load version for binding: %w", err)
	}
	if versionStatus != "ACTIVE" || policyStatus != "ACTIVE" || !hasSnapshot ||
		inputSchema != ContextSchemaVersionV2 {
		return PolicyBinding{}, fmt.Errorf(
			"%w: %s is %s (policy %s, schema %s, signed=%v)",
			ErrPolicyVersionNotBindable, versionID, versionStatus, policyStatus, inputSchema, hasSnapshot,
		)
	}

	var result PolicyBinding
	err = policyTx.QueryRow(ctx, `
		INSERT INTO policy_bindings (pool_id, operation, policy_version_id, bound_by)
		VALUES ($1::uuid, $2, $3::uuid, $4)
		ON CONFLICT (pool_id, operation) DO UPDATE
		SET policy_version_id = EXCLUDED.policy_version_id,
		    bound_by = EXCLUDED.bound_by,
		    updated_at = now()
		RETURNING `+bindingColumns,
		poolID, operation, versionID, boundBy,
	).Scan(
		&result.PoolID,
		&result.Operation,
		&result.PolicyVersionID,
		&result.BoundBy,
		&result.CreatedAt,
		&result.UpdatedAt,
	)
	if err != nil {
		return PolicyBinding{}, fmt.Errorf("policy: upsert binding: %w", err)
	}

	metadata, err := json.Marshal(struct {
		PoolID          string `json:"pool_id"`
		Operation       string `json:"operation"`
		PolicyVersionID string `json:"policy_version_id"`
	}{PoolID: poolID, Operation: operation, PolicyVersionID: versionID})
	if err != nil {
		return PolicyBinding{}, fmt.Errorf("policy: encode binding audit: %w", err)
	}
	if _, err := runtimepkg.WriteAuditLogInCommand(ctx, tx, runtimepkg.AuditLogInput{
		ActorRef:   boundBy,
		Action:     AuditActionPolicyBindingSet,
		EntityType: "policy_binding",
		EntityID:   poolID,
		Metadata:   metadata,
	}); err != nil {
		return PolicyBinding{}, fmt.Errorf("policy: audit binding update: %w", err)
	}

	if err := completeCommand(ctx, ledgerTx, ScopeSetPolicyBinding, key, statusOK, result); err != nil {
		return PolicyBinding{}, err
	}
	return result, nil
}

// GetPolicyBinding returns the binding for one pool operation.
func GetPolicyBinding(ctx context.Context, tx *database.Tx, poolID, operation string) (PolicyBinding, error) {
	if tx == nil {
		return PolicyBinding{}, fmt.Errorf("%w: transaction is nil", ErrInvalidInput)
	}
	policyTx, err := tx.Scoped(database.Policy)
	if err != nil {
		return PolicyBinding{}, err
	}
	poolID = strings.TrimSpace(poolID)
	if err := validateBindingUUID("pool_id", poolID); err != nil {
		return PolicyBinding{}, err
	}
	normalized, err := normalizeBindingOperation(operation)
	if err != nil {
		return PolicyBinding{}, err
	}
	return loadPolicyBinding(ctx, policyTx, poolID, normalized)
}

// ListPolicyBindings lists bindings ordered by pool_id then operation.
func ListPolicyBindings(ctx context.Context, tx *database.Tx, input ListPolicyBindingsInput) ([]PolicyBinding, error) {
	if tx == nil {
		return nil, fmt.Errorf("%w: transaction is nil", ErrInvalidInput)
	}
	policyTx, err := tx.Scoped(database.Policy)
	if err != nil {
		return nil, err
	}
	conditions := make([]string, 0, 2)
	args := make([]any, 0, 2)
	if poolID := strings.TrimSpace(input.PoolID); poolID != "" {
		if err := validateBindingUUID("pool_id", poolID); err != nil {
			return nil, err
		}
		args = append(args, poolID)
		conditions = append(conditions, fmt.Sprintf("pool_id = $%d::uuid", len(args)))
	}
	if operation := strings.TrimSpace(input.Operation); operation != "" {
		normalized, err := normalizeBindingOperation(operation)
		if err != nil {
			return nil, err
		}
		args = append(args, normalized)
		conditions = append(conditions, fmt.Sprintf("operation = $%d", len(args)))
	}
	query := `SELECT ` + bindingColumns + ` FROM policy_bindings`
	if len(conditions) > 0 {
		query += ` WHERE ` + strings.Join(conditions, " AND ")
	}
	query += ` ORDER BY pool_id, operation`
	rows, err := policyTx.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("policy: list bindings: %w", err)
	}
	defer rows.Close()

	bindings := make([]PolicyBinding, 0)
	for rows.Next() {
		var binding PolicyBinding
		if err := rows.Scan(
			&binding.PoolID,
			&binding.Operation,
			&binding.PolicyVersionID,
			&binding.BoundBy,
			&binding.CreatedAt,
			&binding.UpdatedAt,
		); err != nil {
			return nil, fmt.Errorf("policy: scan binding: %w", err)
		}
		bindings = append(bindings, binding)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("policy: iterate bindings: %w", err)
	}
	return bindings, nil
}

// EvaluateBoundPolicyInCommand evaluates the exact policy version pinned for a
// pool operation in the caller-owned command transaction. A missing binding
// fails closed. Bound writes must use the v2 mutation/actor context. The pinned
// version must still be ACTIVE or SUPERSEDED with a signed snapshot; DRAFT and
// RETIRED versions are rejected.
func EvaluateBoundPolicyInCommand(ctx context.Context, tx *database.Tx, engine *Engine, input BoundPolicyEvalInput) (EvalResult, error) {
	_, policyTx, err := policyScopes(tx)
	if err != nil {
		return EvalResult{}, err
	}
	if engine == nil {
		return EvalResult{}, fmt.Errorf("%w: policy engine is required", ErrInvalidInput)
	}
	poolID := strings.TrimSpace(input.PoolID)
	if err := validateBindingUUID("pool_id", poolID); err != nil {
		return EvalResult{}, err
	}
	operation, err := normalizeBindingOperation(input.Operation)
	if err != nil {
		return EvalResult{}, err
	}
	inputSchemaVersion := strings.TrimSpace(input.InputSchemaVersion)
	if inputSchemaVersion != ContextSchemaVersionV2 {
		return EvalResult{}, fmt.Errorf(
			"%w: bound writes require input_schema_version %q, got %q",
			ErrInvalidInput, ContextSchemaVersionV2, inputSchemaVersion,
		)
	}
	if input.Context == nil || input.Context.GetMutation() == nil || input.Context.GetActor() == nil {
		return EvalResult{}, fmt.Errorf(
			"%w: bound writes require mutation and actor context", ErrInvalidInput,
		)
	}
	if input.Context.GetPool().GetPoolId() != poolID {
		return EvalResult{}, fmt.Errorf(
			"%w: context pool_id %q does not match bound pool %q",
			ErrInvalidInput, input.Context.GetPool().GetPoolId(), poolID,
		)
	}
	if input.Context.GetMutation().GetOperation() != operation {
		return EvalResult{}, fmt.Errorf(
			"%w: context mutation operation %q does not match bound operation %q",
			ErrInvalidInput, input.Context.GetMutation().GetOperation(), operation,
		)
	}
	actorSubject := strings.TrimSpace(input.Actor.Subject)
	if actorSubject == "" {
		return EvalResult{}, fmt.Errorf("%w: server-derived actor is required", ErrInvalidInput)
	}

	binding, err := loadPolicyBinding(ctx, policyTx, poolID, operation)
	if err != nil {
		return EvalResult{}, err
	}

	var policyKey, status, inputSchema, expression string
	var version int32
	err = policyTx.QueryRow(ctx, `
		SELECT p.policy_key, pv.version, pv.status, pv.input_schema_version, pv.expression
		FROM policy_versions pv
		JOIN policies p ON p.id = pv.policy_id
		WHERE pv.id = $1::uuid`, binding.PolicyVersionID).Scan(
		&policyKey, &version, &status, &inputSchema, &expression,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return EvalResult{}, fmt.Errorf("%w: %s", ErrPolicyVersionNotFound, binding.PolicyVersionID)
		}
		return EvalResult{}, fmt.Errorf("policy: load bound policy version: %w", err)
	}
	if status != "ACTIVE" && status != "SUPERSEDED" {
		return EvalResult{}, fmt.Errorf(
			"%w: bound policy version %s is %s",
			ErrPolicyVersionNotEvaluable, binding.PolicyVersionID, status,
		)
	}
	if inputSchema != ContextSchemaVersionV2 {
		return EvalResult{}, fmt.Errorf(
			"%w: bound policy version %s uses schema %q, want %q",
			ErrPolicyVersionNotEvaluable, binding.PolicyVersionID, inputSchema, ContextSchemaVersionV2,
		)
	}
	if strings.Contains(expression, "available_pool_cash") && input.Context.GetPool().GetAvailablePoolCash() == nil {
		return EvalResult{}, fmt.Errorf(
			"%w: pool.available_pool_cash has no authoritative per-pool ledger cash source",
			ErrPolicyContextUnavailable,
		)
	}

	normalized := proto.Clone(input.Context).(*policyv1.EvalContext)
	normalized.Actor = &policyv1.EvalActorContext{
		Subject:       actorSubject,
		Roles:         append([]string(nil), input.Actor.Roles...),
		ParticipantId: strings.TrimSpace(input.Actor.ParticipantID),
	}
	return evaluatePolicyInCommand(ctx, policyTx, engine, EvalCommandInput{
		PolicyKey:          policyKey,
		Version:            version,
		InputSchemaVersion: inputSchemaVersion,
		Context:            normalized,
	})
}

func loadPolicyBinding(ctx context.Context, policyTx *database.ModuleTx, poolID, operation string) (PolicyBinding, error) {
	var binding PolicyBinding
	err := policyTx.QueryRow(ctx, `
		SELECT `+bindingColumns+`
		FROM policy_bindings
		WHERE pool_id = $1::uuid AND operation = $2`, poolID, operation).Scan(
		&binding.PoolID,
		&binding.Operation,
		&binding.PolicyVersionID,
		&binding.BoundBy,
		&binding.CreatedAt,
		&binding.UpdatedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return PolicyBinding{}, fmt.Errorf("%w: %s/%s", ErrBindingNotFound, poolID, operation)
		}
		return PolicyBinding{}, fmt.Errorf("policy: load binding: %w", err)
	}
	return binding, nil
}

func normalizeBindingOperation(value string) (string, error) {
	operation := strings.ToUpper(strings.TrimSpace(value))
	switch operation {
	case OperationAllocation, OperationRevision, OperationTransfer:
		return operation, nil
	default:
		return "", fmt.Errorf("%w: %q", ErrInvalidOperation, value)
	}
}

func validateBindingUUID(field, value string) error {
	if !bindingUUIDPattern.MatchString(value) {
		return fmt.Errorf("%w: %s must be a UUID", ErrInvalidInput, field)
	}
	return nil
}
