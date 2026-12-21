package policy

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	policyv1 "github.com/ugurkorkmaz/tranche/gen/go/tranche/policy/v1"
	"github.com/ugurkorkmaz/tranche/internal/database"
	"github.com/ugurkorkmaz/tranche/internal/ledger"
)

const (
	// ScopeRegisterSigningKey is the idempotency scope for RegisterSigningKey.
	ScopeRegisterSigningKey = "policy.register_signing_key"
	// ScopeCreatePolicy is the idempotency scope for CreatePolicy.
	ScopeCreatePolicy = "policy.create_policy"
	// ScopeCreatePolicyVersion is the idempotency scope for CreatePolicyVersion.
	ScopeCreatePolicyVersion = "policy.create_policy_version"
	// ScopeActivatePolicyVersion is the idempotency scope for ActivatePolicyVersion.
	ScopeActivatePolicyVersion = "policy.activate_policy_version"
	// ScopeEvaluatePolicy is the idempotency scope for EvaluatePolicy.
	ScopeEvaluatePolicy = "policy.evaluate"

	// SupportedAlgorithmEd25519 is the signature algorithm for policy snapshots.
	SupportedAlgorithmEd25519 = "ed25519"

	statusCreated = 201
	statusOK      = 200
)

var policyKeyPattern = regexp.MustCompile(`^[a-z][a-z0-9_.-]*$`)

// SigningKey is the public half of a policy signing key.
type SigningKey struct {
	Replayed  bool       `json:"-"`
	ID        string     `json:"id"`
	Algorithm string     `json:"algorithm"`
	PublicKey []byte     `json:"public_key"`
	Status    string     `json:"status"`
	CreatedAt time.Time  `json:"created_at"`
	RetiredAt *time.Time `json:"retired_at,omitempty"`
}

// Policy is one versioned policy header.
type Policy struct {
	Replayed    bool      `json:"-"`
	ID          string    `json:"id"`
	PolicyKey   string    `json:"policy_key"`
	Name        string    `json:"name"`
	Description string    `json:"description,omitempty"`
	Status      string    `json:"status"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

// PolicyVersion is one immutable policy expression version.
type PolicyVersion struct {
	Replayed           bool            `json:"-"`
	ID                 string          `json:"id"`
	PolicyID           string          `json:"policy_id"`
	Version            int32           `json:"version"`
	Expression         string          `json:"expression"`
	InputSchemaVersion string          `json:"input_schema_version"`
	Checksum           []byte          `json:"checksum"`
	Status             string          `json:"status"`
	CreatedBy          string          `json:"created_by,omitempty"`
	CreatedAt          time.Time       `json:"created_at"`
	ActivatedAt        *time.Time      `json:"activated_at,omitempty"`
	Snapshot           *SignedSnapshot `json:"snapshot,omitempty"`
}

// GetPolicyResult contains a policy and its versions ordered by version.
type GetPolicyResult struct {
	Policy   Policy          `json:"policy"`
	Versions []PolicyVersion `json:"versions"`
}

// RegisterSigningKeyInput registers an Ed25519 public key.
type RegisterSigningKeyInput struct {
	IdempotencyKey string
	ID             string
	Algorithm      string
	PublicKey      []byte
}

// CreatePolicyInput creates a draft policy header.
type CreatePolicyInput struct {
	IdempotencyKey string
	PolicyKey      string
	Name           string
	Description    string
}

// CreatePolicyVersionInput compiles and stores a new policy version. Version 0
// asks the engine to allocate the next version number for the policy.
type CreatePolicyVersionInput struct {
	IdempotencyKey     string
	PolicyKey          string
	Version            int32
	Expression         string
	InputSchemaVersion string
	CreatedBy          string
}

// ActivatePolicyVersionInput activates a draft version with its signed snapshot.
type ActivatePolicyVersionInput struct {
	IdempotencyKey string
	PolicyKey      string
	Version        int32
	Snapshot       SignedSnapshot
}

// EvalInput evaluates one policy version and writes an evaluation trace.
type EvalInput struct {
	IdempotencyKey     string
	PolicyKey          string
	Version            int32
	InputSchemaVersion string
	Context            *policyv1.EvalContext
}

// EvalCommandInput evaluates a policy version inside a caller-owned command.
type EvalCommandInput struct {
	PolicyKey          string
	Version            int32
	InputSchemaVersion string
	Context            *policyv1.EvalContext
}

// EvalResult is the stored response for an evaluation command.
type EvalResult struct {
	PolicyKey     string `json:"policy_key"`
	Version       int32  `json:"version"`
	Result        bool   `json:"result"`
	ReasonCode    string `json:"reason_code"`
	InputDigest   []byte `json:"input_digest"`
	TraceID       string `json:"trace_id"`
	PolicyVersion string `json:"policy_version"`
	Replayed      bool   `json:"-"`
}

// RegisterSigningKey registers a public signing key using caller-owned idempotency.
func RegisterSigningKey(ctx context.Context, tx *database.Tx, input RegisterSigningKeyInput) (SigningKey, error) {
	ledgerTx, policyTx, err := policyScopes(tx)
	if err != nil {
		return SigningKey{}, err
	}
	key, err := validateIdempotencyKey(input.IdempotencyKey)
	if err != nil {
		return SigningKey{}, err
	}
	id := strings.TrimSpace(input.ID)
	algorithm := strings.ToLower(strings.TrimSpace(input.Algorithm))
	if id == "" {
		return SigningKey{}, fmt.Errorf("%w: signing key id is required", ErrInvalidInput)
	}
	if algorithm != SupportedAlgorithmEd25519 {
		return SigningKey{}, fmt.Errorf("%w: %s", ErrUnsupportedAlgorithm, input.Algorithm)
	}
	if len(input.PublicKey) != ed25519.PublicKeySize {
		return SigningKey{}, fmt.Errorf("%w: ed25519 public key must be %d bytes", ErrInvalidInput, ed25519.PublicKeySize)
	}

	claim, err := claimCommand(ctx, ledgerTx, ScopeRegisterSigningKey, key, struct {
		ID        string `json:"id"`
		Algorithm string `json:"algorithm"`
		PublicKey []byte `json:"public_key"`
	}{ID: id, Algorithm: algorithm, PublicKey: input.PublicKey})
	if err != nil {
		return SigningKey{}, err
	}
	if claim.Replay != nil {
		result, err := replayResult[SigningKey](claim)
		if err != nil {
			return SigningKey{}, err
		}
		result.Replayed = true
		return result, nil
	}

	result := SigningKey{ID: id, Algorithm: algorithm, PublicKey: input.PublicKey}
	err = policyTx.QueryRow(ctx, `
		INSERT INTO signing_keys (id, algorithm, public_key)
		VALUES ($1, $2, $3)
		RETURNING status, created_at`, result.ID, result.Algorithm, result.PublicKey).Scan(
		&result.Status, &result.CreatedAt,
	)
	if err != nil {
		if isUniqueViolation(err) {
			return SigningKey{}, fmt.Errorf("%w: %s", ErrSigningKeyExists, id)
		}
		return SigningKey{}, fmt.Errorf("policy: insert signing key: %w", err)
	}
	if err := completeCommand(ctx, ledgerTx, ScopeRegisterSigningKey, key, statusCreated, result); err != nil {
		return SigningKey{}, err
	}
	return result, nil
}

// CreatePolicy creates a draft policy header using caller-owned idempotency.
func CreatePolicy(ctx context.Context, tx *database.Tx, input CreatePolicyInput) (Policy, error) {
	ledgerTx, policyTx, err := policyScopes(tx)
	if err != nil {
		return Policy{}, err
	}
	key, err := validateIdempotencyKey(input.IdempotencyKey)
	if err != nil {
		return Policy{}, err
	}
	policyKey := strings.TrimSpace(input.PolicyKey)
	name := strings.TrimSpace(input.Name)
	if !policyKeyPattern.MatchString(policyKey) {
		return Policy{}, fmt.Errorf("%w: policy_key %q must match %s", ErrInvalidInput, policyKey, policyKeyPattern.String())
	}
	if name == "" {
		return Policy{}, fmt.Errorf("%w: policy name is required", ErrInvalidInput)
	}

	claim, err := claimCommand(ctx, ledgerTx, ScopeCreatePolicy, key, struct {
		PolicyKey   string `json:"policy_key"`
		Name        string `json:"name"`
		Description string `json:"description,omitempty"`
	}{PolicyKey: policyKey, Name: name, Description: input.Description})
	if err != nil {
		return Policy{}, err
	}
	if claim.Replay != nil {
		result, err := replayResult[Policy](claim)
		if err != nil {
			return Policy{}, err
		}
		result.Replayed = true
		return result, nil
	}

	result := Policy{PolicyKey: policyKey, Name: name, Description: input.Description}
	err = policyTx.QueryRow(ctx, `
		INSERT INTO policies (policy_key, name, description)
		VALUES ($1, $2, NULLIF($3, ''))
		RETURNING id::text, COALESCE(description, ''), status, created_at, updated_at`,
		result.PolicyKey, result.Name, result.Description,
	).Scan(&result.ID, &result.Description, &result.Status, &result.CreatedAt, &result.UpdatedAt)
	if err != nil {
		if isUniqueViolation(err) {
			return Policy{}, fmt.Errorf("%w: %s", ErrPolicyExists, policyKey)
		}
		return Policy{}, fmt.Errorf("policy: insert policy: %w", err)
	}
	if err := completeCommand(ctx, ledgerTx, ScopeCreatePolicy, key, statusCreated, result); err != nil {
		return Policy{}, err
	}
	return result, nil
}

// CreatePolicyVersion validates CEL, stores a new draft version, and warms the AST cache.
func CreatePolicyVersion(ctx context.Context, tx *database.Tx, engine *Engine, input CreatePolicyVersionInput) (PolicyVersion, error) {
	ledgerTx, policyTx, err := policyScopes(tx)
	if err != nil {
		return PolicyVersion{}, err
	}
	if engine == nil {
		return PolicyVersion{}, fmt.Errorf("%w: policy engine is required", ErrInvalidInput)
	}
	key, err := validateIdempotencyKey(input.IdempotencyKey)
	if err != nil {
		return PolicyVersion{}, err
	}
	policyKey := strings.TrimSpace(input.PolicyKey)
	if policyKey == "" {
		return PolicyVersion{}, fmt.Errorf("%w: policy_key is required", ErrInvalidInput)
	}
	inputSchemaVersion := strings.TrimSpace(input.InputSchemaVersion)
	if inputSchemaVersion != ContextSchemaVersion {
		return PolicyVersion{}, fmt.Errorf(
			"%w: input_schema_version %q is not supported",
			ErrInvalidInput, inputSchemaVersion,
		)
	}
	if err := engine.ValidateExpression(input.Expression); err != nil {
		return PolicyVersion{}, err
	}
	checksum := sha256.Sum256([]byte(input.Expression))

	claim, err := claimCommand(ctx, ledgerTx, ScopeCreatePolicyVersion, key, struct {
		PolicyKey          string `json:"policy_key"`
		Version            int32  `json:"version,omitempty"`
		Expression         string `json:"expression"`
		InputSchemaVersion string `json:"input_schema_version"`
		CreatedBy          string `json:"created_by,omitempty"`
		Checksum           []byte `json:"checksum"`
	}{
		PolicyKey:          policyKey,
		Version:            input.Version,
		Expression:         input.Expression,
		InputSchemaVersion: inputSchemaVersion,
		CreatedBy:          input.CreatedBy,
		Checksum:           checksum[:],
	})
	if err != nil {
		return PolicyVersion{}, err
	}
	if claim.Replay != nil {
		result, err := replayResult[PolicyVersion](claim)
		if err != nil {
			return PolicyVersion{}, err
		}
		result.Replayed = true
		return result, nil
	}

	var policyID string
	err = policyTx.QueryRow(ctx, `
		SELECT id::text FROM policies WHERE policy_key = $1 FOR UPDATE`, policyKey).Scan(&policyID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return PolicyVersion{}, fmt.Errorf("%w: %s", ErrPolicyNotFound, policyKey)
		}
		return PolicyVersion{}, fmt.Errorf("policy: load policy for version: %w", err)
	}

	version := input.Version
	if version == 0 {
		err = policyTx.QueryRow(ctx, `
			SELECT COALESCE(MAX(version), 0) + 1
			FROM policy_versions
			WHERE policy_id = $1::uuid`, policyID).Scan(&version)
		if err != nil {
			return PolicyVersion{}, fmt.Errorf("policy: allocate next version: %w", err)
		}
	}
	if version <= 0 {
		return PolicyVersion{}, fmt.Errorf("%w: version must be positive", ErrInvalidInput)
	}

	result := PolicyVersion{
		PolicyID:           policyID,
		Version:            version,
		Expression:         input.Expression,
		InputSchemaVersion: inputSchemaVersion,
		Checksum:           checksum[:],
		CreatedBy:          input.CreatedBy,
	}
	err = policyTx.QueryRow(ctx, `
		INSERT INTO policy_versions (
			policy_id, version, expression, input_schema_version, checksum, created_by
		)
		VALUES ($1::uuid, $2, $3, $4, $5, NULLIF($6, ''))
		RETURNING id::text, status, created_at`,
		result.PolicyID, result.Version, result.Expression,
		result.InputSchemaVersion, result.Checksum, result.CreatedBy,
	).Scan(&result.ID, &result.Status, &result.CreatedAt)
	if err != nil {
		if isUniqueViolation(err) {
			return PolicyVersion{}, fmt.Errorf("%w: %s@%d", ErrPolicyVersionExists, policyKey, version)
		}
		return PolicyVersion{}, fmt.Errorf("policy: insert policy version: %w", err)
	}

	if _, err := engine.CompileRule(RuleKey{
		PolicyKey: policyKey,
		Version:   version,
		Checksum:  result.Checksum,
	}, result.Expression); err != nil {
		return PolicyVersion{}, err
	}

	if err := completeCommand(ctx, ledgerTx, ScopeCreatePolicyVersion, key, statusCreated, result); err != nil {
		return PolicyVersion{}, err
	}
	return result, nil
}

// ActivatePolicyVersion verifies a signed snapshot, supersedes the previous
// active version, and activates the draft version in one command.
func ActivatePolicyVersion(ctx context.Context, tx *database.Tx, input ActivatePolicyVersionInput) (PolicyVersion, error) {
	ledgerTx, policyTx, err := policyScopes(tx)
	if err != nil {
		return PolicyVersion{}, err
	}
	key, err := validateIdempotencyKey(input.IdempotencyKey)
	if err != nil {
		return PolicyVersion{}, err
	}
	policyKey := strings.TrimSpace(input.PolicyKey)
	if policyKey == "" || input.Version <= 0 {
		return PolicyVersion{}, fmt.Errorf("%w: policy_key and positive version are required", ErrInvalidInput)
	}
	snapshot := input.Snapshot
	snapshot.SignedAt = snapshot.SignedAt.UTC()
	snapshot.SignatureAlgorithm = strings.ToLower(strings.TrimSpace(snapshot.SignatureAlgorithm))

	claim, err := claimCommand(ctx, ledgerTx, ScopeActivatePolicyVersion, key, struct {
		PolicyKey          string `json:"policy_key"`
		Version            int32  `json:"version"`
		Payload            []byte `json:"payload"`
		PayloadChecksum    []byte `json:"payload_checksum"`
		SignatureAlgorithm string `json:"signature_algorithm"`
		SigningKeyID       string `json:"signing_key_id"`
		Signature          []byte `json:"signature"`
		SignedAt           string `json:"signed_at"`
	}{
		PolicyKey:          policyKey,
		Version:            input.Version,
		Payload:            snapshot.Payload,
		PayloadChecksum:    snapshot.PayloadChecksum,
		SignatureAlgorithm: snapshot.SignatureAlgorithm,
		SigningKeyID:       snapshot.SigningKeyID,
		Signature:          snapshot.Signature,
		SignedAt:           snapshot.SignedAt.Format(time.RFC3339Nano),
	})
	if err != nil {
		return PolicyVersion{}, err
	}
	if claim.Replay != nil {
		result, err := replayResult[PolicyVersion](claim)
		if err != nil {
			return PolicyVersion{}, err
		}
		result.Replayed = true
		return result, nil
	}

	version, err := loadPolicyVersion(ctx, policyTx, policyKey, input.Version, true)
	if err != nil {
		return PolicyVersion{}, err
	}
	if version.Status != "DRAFT" {
		return PolicyVersion{}, fmt.Errorf(
			"%w: %s@%d is %s", ErrPolicyVersionNotActivatable, policyKey, input.Version, version.Status,
		)
	}

	var signingKey SigningKey
	var retiredAt sql.NullTime
	err = policyTx.QueryRow(ctx, `
		SELECT id, algorithm, public_key, status, created_at, retired_at
		FROM signing_keys
		WHERE id = $1`, snapshot.SigningKeyID).Scan(
		&signingKey.ID,
		&signingKey.Algorithm,
		&signingKey.PublicKey,
		&signingKey.Status,
		&signingKey.CreatedAt,
		&retiredAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return PolicyVersion{}, fmt.Errorf("%w: %s", ErrSigningKeyNotFound, snapshot.SigningKeyID)
		}
		return PolicyVersion{}, fmt.Errorf("policy: load signing key: %w", err)
	}
	if retiredAt.Valid {
		retired := retiredAt.Time
		signingKey.RetiredAt = &retired
	}
	if err := verifySignedSnapshot(
		policyKey,
		version.Version,
		version.Expression,
		version.InputSchemaVersion,
		version.Checksum,
		signingKey,
		snapshot,
	); err != nil {
		return PolicyVersion{}, err
	}

	var snapshotCreated time.Time
	err = policyTx.QueryRow(ctx, `
		INSERT INTO policy_snapshots (
			policy_version_id, payload, payload_checksum,
			signature_algorithm, signing_key_id, signature, signed_at
		)
		VALUES ($1::uuid, $2, $3, $4, $5, $6, $7)
		RETURNING id::text, created_at`,
		version.ID,
		snapshot.Payload,
		snapshot.PayloadChecksum,
		snapshot.SignatureAlgorithm,
		snapshot.SigningKeyID,
		snapshot.Signature,
		snapshot.SignedAt,
	).Scan(&snapshot.ID, &snapshotCreated)
	if err != nil {
		if isUniqueViolation(err) {
			return PolicyVersion{}, fmt.Errorf("%w: snapshot already exists for %s@%d",
				ErrPolicyVersionNotActivatable, policyKey, version.Version)
		}
		return PolicyVersion{}, fmt.Errorf("policy: insert policy snapshot: %w", err)
	}

	if _, err := policyTx.Exec(ctx, `
		UPDATE policy_versions
		SET status = 'SUPERSEDED'
		WHERE policy_id = $1::uuid AND status = 'ACTIVE' AND id <> $2::uuid`,
		version.PolicyID, version.ID); err != nil {
		return PolicyVersion{}, fmt.Errorf("policy: supersede active version: %w", err)
	}

	var activatedAt time.Time
	err = policyTx.QueryRow(ctx, `
		UPDATE policy_versions
		SET status = 'ACTIVE', activated_at = now()
		WHERE id = $1::uuid
		RETURNING activated_at`, version.ID).Scan(&activatedAt)
	if err != nil {
		return PolicyVersion{}, fmt.Errorf("policy: activate version: %w", err)
	}
	if _, err := policyTx.Exec(ctx, `
		UPDATE policies
		SET status = 'ACTIVE', updated_at = now()
		WHERE id = $1::uuid`, version.PolicyID); err != nil {
		return PolicyVersion{}, fmt.Errorf("policy: activate policy: %w", err)
	}

	version.Status = "ACTIVE"
	version.ActivatedAt = &activatedAt
	version.Snapshot = &snapshot
	if err := completeCommand(ctx, ledgerTx, ScopeActivatePolicyVersion, key, statusOK, version); err != nil {
		return PolicyVersion{}, err
	}
	return version, nil
}

// EvaluatePolicy compiles/uses the cached AST, evaluates a signed policy
// version, writes an immutable eval_traces row, and stores the idempotent response.
func EvaluatePolicy(ctx context.Context, tx *database.Tx, engine *Engine, input EvalInput) (EvalResult, error) {
	ledgerTx, policyTx, err := policyScopes(tx)
	if err != nil {
		return EvalResult{}, err
	}
	if engine == nil {
		return EvalResult{}, fmt.Errorf("%w: policy engine is required", ErrInvalidInput)
	}
	key, err := validateIdempotencyKey(input.IdempotencyKey)
	if err != nil {
		return EvalResult{}, err
	}
	commandInput, err := validateEvalCommandInput(EvalCommandInput{
		PolicyKey:          input.PolicyKey,
		Version:            input.Version,
		InputSchemaVersion: input.InputSchemaVersion,
		Context:            input.Context,
	})
	if err != nil {
		return EvalResult{}, err
	}
	normalizedContext, rawContext, err := normalizeEvalContext(commandInput.Context)
	if err != nil {
		return EvalResult{}, err
	}
	contextDigest := sha256.Sum256(rawContext)

	claim, err := claimCommand(ctx, ledgerTx, ScopeEvaluatePolicy, key, struct {
		PolicyKey          string `json:"policy_key"`
		Version            int32  `json:"version"`
		InputSchemaVersion string `json:"input_schema_version"`
		ContextDigest      []byte `json:"context_digest"`
	}{
		PolicyKey:          commandInput.PolicyKey,
		Version:            commandInput.Version,
		InputSchemaVersion: commandInput.InputSchemaVersion,
		ContextDigest:      contextDigest[:],
	})
	if err != nil {
		return EvalResult{}, err
	}
	if claim.Replay != nil {
		result, err := replayResult[EvalResult](claim)
		if err != nil {
			return EvalResult{}, err
		}
		result.Replayed = true
		return result, nil
	}

	commandInput.Context = normalizedContext
	result, err := evaluatePolicyInCommand(ctx, policyTx, engine, commandInput)
	if err != nil {
		return EvalResult{}, err
	}
	if err := completeCommand(ctx, ledgerTx, ScopeEvaluatePolicy, key, statusOK, result); err != nil {
		return EvalResult{}, err
	}
	return result, nil
}

// EvaluatePolicyInCommand evaluates a signed policy version and writes its
// eval_traces row without touching the ledger idempotency store. The caller
// owns the surrounding idempotency claim and transaction.
func EvaluatePolicyInCommand(ctx context.Context, tx *database.Tx, engine *Engine, input EvalCommandInput) (EvalResult, error) {
	_, policyTx, err := policyScopes(tx)
	if err != nil {
		return EvalResult{}, err
	}
	if engine == nil {
		return EvalResult{}, fmt.Errorf("%w: policy engine is required", ErrInvalidInput)
	}
	commandInput, err := validateEvalCommandInput(input)
	if err != nil {
		return EvalResult{}, err
	}
	return evaluatePolicyInCommand(ctx, policyTx, engine, commandInput)
}

func validateEvalCommandInput(input EvalCommandInput) (EvalCommandInput, error) {
	policyKey := strings.TrimSpace(input.PolicyKey)
	inputSchemaVersion := strings.TrimSpace(input.InputSchemaVersion)
	if policyKey == "" || input.Version <= 0 {
		return EvalCommandInput{}, fmt.Errorf("%w: policy_key and positive version are required", ErrInvalidInput)
	}
	if inputSchemaVersion != ContextSchemaVersion {
		return EvalCommandInput{}, fmt.Errorf(
			"%w: input_schema_version %q is not supported",
			ErrInvalidInput, inputSchemaVersion,
		)
	}
	input.PolicyKey = policyKey
	input.InputSchemaVersion = inputSchemaVersion
	return input, nil
}

func evaluatePolicyInCommand(ctx context.Context, policyTx *database.ModuleTx, engine *Engine, input EvalCommandInput) (EvalResult, error) {
	normalizedContext, _, err := normalizeEvalContext(input.Context)
	if err != nil {
		return EvalResult{}, err
	}
	version, err := loadPolicyVersion(ctx, policyTx, input.PolicyKey, input.Version, false)
	if err != nil {
		return EvalResult{}, err
	}
	if version.Status == "DRAFT" {
		return EvalResult{}, fmt.Errorf(
			"%w: %s@%d is draft", ErrPolicyVersionNotEvaluable, input.PolicyKey, input.Version,
		)
	}
	if version.InputSchemaVersion != input.InputSchemaVersion {
		return EvalResult{}, fmt.Errorf(
			"%w: input_schema_version %q does not match version schema %q",
			ErrInvalidInput, input.InputSchemaVersion, version.InputSchemaVersion,
		)
	}

	snapshot, err := loadPolicySnapshot(ctx, policyTx, version.ID)
	if err != nil {
		return EvalResult{}, err
	}
	version.Snapshot = &snapshot

	rule, err := engine.CompileRule(RuleKey{
		PolicyKey: input.PolicyKey,
		Version:   version.Version,
		Checksum:  version.Checksum,
	}, version.Expression)
	if err != nil {
		return EvalResult{}, err
	}
	outcome, err := engine.EvaluateCompiled(ctx, rule, normalizedContext)
	if err != nil {
		return EvalResult{}, err
	}

	resultBody, err := json.Marshal(struct {
		Result bool `json:"result"`
	}{Result: outcome.Result})
	if err != nil {
		return EvalResult{}, fmt.Errorf("policy: encode trace result: %w", err)
	}
	var traceID string
	err = policyTx.QueryRow(ctx, `
		INSERT INTO eval_traces (
			policy_key, policy_version, reason_code, input_digest,
			input_summary, result, duration_us, snapshot_id
		)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8::uuid)
		RETURNING id::text`,
		input.PolicyKey,
		version.Version,
		outcome.ReasonCode,
		outcome.InputDigest,
		[]byte(outcome.InputSummary),
		resultBody,
		outcome.Duration.Microseconds(),
		snapshot.ID,
	).Scan(&traceID)
	if err != nil {
		return EvalResult{}, fmt.Errorf("policy: insert eval trace: %w", err)
	}

	return EvalResult{
		PolicyKey:     input.PolicyKey,
		Version:       version.Version,
		Result:        outcome.Result,
		ReasonCode:    outcome.ReasonCode,
		InputDigest:   outcome.InputDigest,
		TraceID:       traceID,
		PolicyVersion: outcome.PolicyVersion,
	}, nil
}

// GetPolicy loads a policy header and its versions ordered by version number.
func GetPolicy(ctx context.Context, tx *database.Tx, policyKey string) (GetPolicyResult, error) {
	if tx == nil {
		return GetPolicyResult{}, fmt.Errorf("%w: transaction is nil", ErrInvalidInput)
	}
	policyTx, err := tx.Scoped(database.Policy)
	if err != nil {
		return GetPolicyResult{}, err
	}
	policyKey = strings.TrimSpace(policyKey)
	if policyKey == "" {
		return GetPolicyResult{}, fmt.Errorf("%w: policy_key is required", ErrInvalidInput)
	}

	var result GetPolicyResult
	err = policyTx.QueryRow(ctx, `
		SELECT id::text, policy_key, name, COALESCE(description, ''), status, created_at, updated_at
		FROM policies
		WHERE policy_key = $1`, policyKey).Scan(
		&result.Policy.ID,
		&result.Policy.PolicyKey,
		&result.Policy.Name,
		&result.Policy.Description,
		&result.Policy.Status,
		&result.Policy.CreatedAt,
		&result.Policy.UpdatedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return GetPolicyResult{}, fmt.Errorf("%w: %s", ErrPolicyNotFound, policyKey)
		}
		return GetPolicyResult{}, fmt.Errorf("policy: load policy: %w", err)
	}

	rows, err := policyTx.Query(ctx, `
		SELECT id::text, policy_id::text, version, expression, input_schema_version,
		       checksum, status, COALESCE(created_by, ''), created_at, activated_at
		FROM policy_versions
		WHERE policy_id = $1::uuid
		ORDER BY version`, result.Policy.ID)
	if err != nil {
		return GetPolicyResult{}, fmt.Errorf("policy: list policy versions: %w", err)
	}
	defer rows.Close()

	result.Versions = make([]PolicyVersion, 0)
	for rows.Next() {
		var version PolicyVersion
		var activatedAt sql.NullTime
		if err := rows.Scan(
			&version.ID,
			&version.PolicyID,
			&version.Version,
			&version.Expression,
			&version.InputSchemaVersion,
			&version.Checksum,
			&version.Status,
			&version.CreatedBy,
			&version.CreatedAt,
			&activatedAt,
		); err != nil {
			return GetPolicyResult{}, fmt.Errorf("policy: scan policy version: %w", err)
		}
		if activatedAt.Valid {
			activated := activatedAt.Time
			version.ActivatedAt = &activated
		}
		result.Versions = append(result.Versions, version)
	}
	if err := rows.Err(); err != nil {
		return GetPolicyResult{}, fmt.Errorf("policy: iterate policy versions: %w", err)
	}
	return result, nil
}

func policyScopes(tx *database.Tx) (*database.ModuleTx, *database.ModuleTx, error) {
	if tx == nil {
		return nil, nil, fmt.Errorf("%w: transaction is nil", ErrInvalidInput)
	}
	ledgerTx, err := tx.Scoped(database.Ledger)
	if err != nil {
		return nil, nil, err
	}
	policyTx, err := tx.Scoped(database.Policy)
	if err != nil {
		return nil, nil, err
	}
	return ledgerTx, policyTx, nil
}

func validateIdempotencyKey(key string) (string, error) {
	key = strings.TrimSpace(key)
	if key == "" {
		return "", fmt.Errorf("%w: idempotency_key is required", ErrInvalidInput)
	}
	return key, nil
}

func claimCommand(ctx context.Context, ledgerTx *database.ModuleTx, scope, key string, hashInput any) (ledger.IdempotencyClaim, error) {
	raw, err := json.Marshal(hashInput)
	if err != nil {
		return ledger.IdempotencyClaim{}, fmt.Errorf("policy: hash request: %w", err)
	}
	sum := sha256.Sum256(raw)
	claim, err := ledger.ClaimIdempotency(ctx, ledgerTx, scope, key, sum[:])
	if err != nil {
		return ledger.IdempotencyClaim{}, fmt.Errorf("policy: claim %s: %w", scope, err)
	}
	return claim, nil
}

func completeCommand(ctx context.Context, ledgerTx *database.ModuleTx, scope, key string, status int, value any) error {
	body, err := json.Marshal(value)
	if err != nil {
		return fmt.Errorf("policy: encode idempotent response: %w", err)
	}
	if err := ledger.CompleteIdempotency(ctx, ledgerTx, scope, key, status, body); err != nil {
		return fmt.Errorf("policy: complete %s: %w", scope, err)
	}
	return nil
}

func replayResult[T any](claim ledger.IdempotencyClaim) (T, error) {
	var result T
	if err := json.Unmarshal(claim.Replay.Body, &result); err != nil {
		return result, fmt.Errorf("policy: decode idempotent response: %w", err)
	}
	return result, nil
}

func loadPolicyVersion(ctx context.Context, policyTx *database.ModuleTx, policyKey string, version int32, lock bool) (PolicyVersion, error) {
	query := `
		SELECT pv.id::text, pv.policy_id::text, pv.version, pv.expression,
		       pv.input_schema_version, pv.checksum, pv.status,
		       COALESCE(pv.created_by, ''), pv.created_at, pv.activated_at
		FROM policy_versions pv
		JOIN policies p ON p.id = pv.policy_id
		WHERE p.policy_key = $1 AND pv.version = $2`
	if lock {
		query += ` FOR UPDATE OF pv`
	}
	var stored PolicyVersion
	var activatedAt sql.NullTime
	err := policyTx.QueryRow(ctx, query, policyKey, version).Scan(
		&stored.ID,
		&stored.PolicyID,
		&stored.Version,
		&stored.Expression,
		&stored.InputSchemaVersion,
		&stored.Checksum,
		&stored.Status,
		&stored.CreatedBy,
		&stored.CreatedAt,
		&activatedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return PolicyVersion{}, fmt.Errorf("%w: %s@%d", ErrPolicyVersionNotFound, policyKey, version)
		}
		return PolicyVersion{}, fmt.Errorf("policy: load policy version: %w", err)
	}
	if activatedAt.Valid {
		activated := activatedAt.Time
		stored.ActivatedAt = &activated
	}
	return stored, nil
}

func loadPolicySnapshot(ctx context.Context, policyTx *database.ModuleTx, policyVersionID string) (SignedSnapshot, error) {
	var snapshot SignedSnapshot
	err := policyTx.QueryRow(ctx, `
		SELECT id::text, payload, payload_checksum, signature_algorithm,
		       signing_key_id, signature, signed_at
		FROM policy_snapshots
		WHERE policy_version_id = $1::uuid`, policyVersionID).Scan(
		&snapshot.ID,
		&snapshot.Payload,
		&snapshot.PayloadChecksum,
		&snapshot.SignatureAlgorithm,
		&snapshot.SigningKeyID,
		&snapshot.Signature,
		&snapshot.SignedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return SignedSnapshot{}, fmt.Errorf("%w: missing signed snapshot", ErrPolicyVersionNotEvaluable)
		}
		return SignedSnapshot{}, fmt.Errorf("policy: load policy snapshot: %w", err)
	}
	return snapshot, nil
}

func isUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}
