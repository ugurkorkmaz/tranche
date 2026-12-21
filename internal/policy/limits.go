package policy

import (
	"errors"
	"fmt"
	"time"
)

var (
	// ErrInvalidExpression means CEL syntax, type checking, or the bool result check failed.
	ErrInvalidExpression = errors.New("policy: invalid CEL expression")
	// ErrLimitExceeded means an expression, input, time, AST, or cost limit was hit.
	ErrLimitExceeded = errors.New("policy: limit exceeded")
	// ErrEvaluationFailed means CEL evaluation returned a non-limit error.
	ErrEvaluationFailed = errors.New("policy: evaluation failed")
	// ErrInvalidInput means a command or context field is missing or malformed.
	ErrInvalidInput = errors.New("policy: invalid input")

	// ErrPolicyNotFound means the requested policy key does not exist.
	ErrPolicyNotFound = errors.New("policy: policy not found")
	// ErrPolicyExists means the policy key already exists.
	ErrPolicyExists = errors.New("policy: policy already exists")
	// ErrPolicyVersionNotFound means the requested policy version does not exist.
	ErrPolicyVersionNotFound = errors.New("policy: policy version not found")
	// ErrPolicyVersionExists means the policy version number already exists.
	ErrPolicyVersionExists = errors.New("policy: policy version already exists")
	// ErrPolicyVersionNotEvaluable means the version is draft or has no signed snapshot.
	ErrPolicyVersionNotEvaluable = errors.New("policy: policy version is not evaluable")
	// ErrPolicyVersionNotActivatable means the version is not in draft status.
	ErrPolicyVersionNotActivatable = errors.New("policy: policy version cannot be activated")
	// ErrSigningKeyNotFound means the signing key id does not exist.
	ErrSigningKeyNotFound = errors.New("policy: signing key not found")
	// ErrSigningKeyExists means the signing key id already exists.
	ErrSigningKeyExists = errors.New("policy: signing key already exists")
	// ErrSigningKeyNotActive means the signing key is retired.
	ErrSigningKeyNotActive = errors.New("policy: signing key is not active")
	// ErrInvalidSnapshot means snapshot fields do not match the policy version or payload hash.
	ErrInvalidSnapshot = errors.New("policy: invalid signed snapshot")
	// ErrInvalidSignature means the Ed25519 signature does not verify.
	ErrInvalidSignature = errors.New("policy: invalid signed snapshot signature")
	// ErrUnsupportedAlgorithm means the signing key or signature algorithm is not ed25519.
	ErrUnsupportedAlgorithm = errors.New("policy: unsupported signature algorithm")
)

// Limits controls the sandbox budget for compiling and evaluating one policy rule.
type Limits struct {
	// MaxExpressionBytes is the maximum CEL expression length in bytes/code points.
	MaxExpressionBytes int
	// MaxASTNodes is the maximum parser/checker expression node count, including macros.
	MaxASTNodes int
	// MaxInputBytes is the maximum deterministic protobuf context size.
	MaxInputBytes int
	// MaxEvalTime is the wall-clock timeout for one evaluation.
	MaxEvalTime time.Duration
	// MaxCostUnits is the CEL runtime cost limit; it bounds work and related memory use.
	MaxCostUnits uint64
}

// DefaultLimits returns the default sandbox budget.
func DefaultLimits() Limits {
	return Limits{
		MaxExpressionBytes: 4096,
		MaxASTNodes:        256,
		MaxInputBytes:      64 * 1024,
		MaxEvalTime:        100 * time.Millisecond,
		MaxCostUnits:       100000,
	}
}

// Validate checks that every limit is positive.
func (l Limits) Validate() error {
	if l.MaxExpressionBytes <= 0 {
		return fmt.Errorf("policy: max expression bytes must be positive")
	}
	if l.MaxASTNodes <= 0 {
		return fmt.Errorf("policy: max AST nodes must be positive")
	}
	if l.MaxInputBytes <= 0 {
		return fmt.Errorf("policy: max input bytes must be positive")
	}
	if l.MaxEvalTime <= 0 {
		return fmt.Errorf("policy: max eval time must be positive")
	}
	if l.MaxCostUnits == 0 {
		return fmt.Errorf("policy: max cost units must be positive")
	}
	return nil
}
