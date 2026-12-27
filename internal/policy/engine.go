package policy

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"

	"cel.dev/cel-go/cel"
	"google.golang.org/protobuf/proto"

	commonv1 "github.com/ugurkorkmaz/tranche/internal/contracts/common/v1"
	policyv1 "github.com/ugurkorkmaz/tranche/internal/contracts/policy/v1"
)

const (
	// ContextSchemaVersion is the legacy v1 evaluation context schema.
	ContextSchemaVersion = ContextSchemaVersionV1
	// ContextSchemaVersionV1 is the original pool/quota/liquidity/clock schema.
	ContextSchemaVersionV1 = "v1"
	// ContextSchemaVersionV2 adds server-derived mutation and actor sections.
	ContextSchemaVersionV2 = "v2"
	// ReasonCodeApproved is stored when a policy expression returns true.
	ReasonCodeApproved = "POLICY_APPROVED"
	// ReasonCodeRejected is stored when a policy expression returns false.
	ReasonCodeRejected = "POLICY_REJECTED"
)

// SupportedContextSchemaVersion reports whether value is a supported schema.
func SupportedContextSchemaVersion(value string) bool {
	return value == ContextSchemaVersionV1 || value == ContextSchemaVersionV2
}

// RuleKey identifies one immutable policy version in the compiled AST cache.
type RuleKey struct {
	PolicyKey string
	Version   int32
	Checksum  []byte
}

// CompiledRule is a type-checked, cached CEL program.
type CompiledRule struct {
	PolicyKey  string
	Version    int32
	Expression string
	Checksum   []byte

	program cel.Program
}

type ruleCacheKey struct {
	policyKey string
	version   int32
	checksum  string
}

// Engine compiles, caches, and evaluates sandboxed policy expressions.
// Its environment exposes only pool, quota, liquidity, and clock context
// variables. No I/O, randomness, or extension functions are registered.
type Engine struct {
	env    *cel.Env
	limits Limits

	mu    sync.RWMutex
	cache map[ruleCacheKey]*CompiledRule
}

// NewEngine creates a sandboxed CEL engine with the given limits.
func NewEngine(limits Limits) (*Engine, error) {
	if err := limits.Validate(); err != nil {
		return nil, err
	}

	env, err := cel.NewEnv(
		cel.Types(
			&policyv1.EvalContext{},
			&policyv1.EvalPoolContext{},
			&policyv1.EvalQuotaContext{},
			&policyv1.EvalLiquidityContext{},
			&policyv1.EvalClockContext{},
			&policyv1.EvalMutationContext{},
			&policyv1.EvalActorContext{},
			&commonv1.Money{},
			&commonv1.CurrencySpec{},
		),
		cel.Variable("pool", cel.ObjectType("tranche.policy.v1.EvalPoolContext")),
		cel.Variable("quota", cel.ObjectType("tranche.policy.v1.EvalQuotaContext")),
		cel.Variable("liquidity", cel.ObjectType("tranche.policy.v1.EvalLiquidityContext")),
		cel.Variable("clock", cel.ObjectType("tranche.policy.v1.EvalClockContext")),
		cel.Variable("mutation", cel.ObjectType("tranche.policy.v1.EvalMutationContext")),
		cel.Variable("actor", cel.ObjectType("tranche.policy.v1.EvalActorContext")),
		cel.ParserExpressionSizeLimit(limits.MaxExpressionBytes),
		cel.ExpressionNodeLimit(limits.MaxASTNodes),
	)
	if err != nil {
		return nil, fmt.Errorf("policy: create CEL environment: %w", err)
	}

	return &Engine{
		env:    env,
		limits: limits,
		cache:  make(map[ruleCacheKey]*CompiledRule),
	}, nil
}

// Limits returns the engine's configured limits.
func (e *Engine) Limits() Limits {
	return e.limits
}

// ValidateExpression compiles and type-checks an expression without caching it.
// The expression must return bool.
func (e *Engine) ValidateExpression(expression string) error {
	_, err := e.compileProgram(expression)
	return err
}

// CompileRule compiles and caches a policy version expression. Repeated calls
// with the same policy key, version, checksum, and expression return the cached rule.
func (e *Engine) CompileRule(key RuleKey, expression string) (*CompiledRule, error) {
	if strings.TrimSpace(key.PolicyKey) == "" {
		return nil, fmt.Errorf("%w: policy key is required", ErrInvalidInput)
	}
	if key.Version <= 0 {
		return nil, fmt.Errorf("%w: policy version must be positive", ErrInvalidInput)
	}
	checksum := append([]byte(nil), key.Checksum...)
	if len(checksum) == 0 {
		sum := sha256.Sum256([]byte(expression))
		checksum = sum[:]
	}
	cacheKey := ruleCacheKey{
		policyKey: key.PolicyKey,
		version:   key.Version,
		checksum:  string(checksum),
	}

	e.mu.RLock()
	cached := e.cache[cacheKey]
	e.mu.RUnlock()
	if cached != nil {
		if cached.Expression != expression {
			return nil, fmt.Errorf("%w: cached rule expression differs for %s@%d",
				ErrInvalidInput, key.PolicyKey, key.Version)
		}
		return cached, nil
	}

	program, err := e.compileProgram(expression)
	if err != nil {
		return nil, err
	}
	rule := &CompiledRule{
		PolicyKey:  key.PolicyKey,
		Version:    key.Version,
		Expression: expression,
		Checksum:   checksum,
		program:    program,
	}

	e.mu.Lock()
	if existing := e.cache[cacheKey]; existing != nil {
		e.mu.Unlock()
		if existing.Expression != expression {
			return nil, fmt.Errorf("%w: cached rule expression differs for %s@%d",
				ErrInvalidInput, key.PolicyKey, key.Version)
		}
		return existing, nil
	}
	e.cache[cacheKey] = rule
	e.mu.Unlock()
	return rule, nil
}

// CachedRuleCount returns the number of compiled rules currently in the cache.
func (e *Engine) CachedRuleCount() int {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return len(e.cache)
}

// EvalOutcome is the raw engine result and trace metadata before storing a trace.
type EvalOutcome struct {
	PolicyKey     string          `json:"policy_key"`
	Version       int32           `json:"version"`
	Result        bool            `json:"result"`
	ReasonCode    string          `json:"reason_code"`
	InputDigest   []byte          `json:"input_digest"`
	InputSummary  json.RawMessage `json:"input_summary"`
	Duration      time.Duration   `json:"duration"`
	CostUnits     uint64          `json:"cost_units"`
	PolicyVersion string          `json:"policy_version"`
}

type evalInputSummary struct {
	PoolID            string `json:"pool_id,omitempty"`
	Currency          string `json:"currency,omitempty"`
	Scale             int32  `json:"scale,omitempty"`
	DeliveryStrategy  string `json:"delivery_strategy,omitempty"`
	AvailablePoolCash int64  `json:"available_pool_cash,omitempty"`
	QuotaID           string `json:"quota_id,omitempty"`
	QuotaState        string `json:"quota_state,omitempty"`
	TargetAmount      int64  `json:"target_amount,omitempty"`
	PaidAmount        int64  `json:"paid_amount,omitempty"`
	ReserveAvailable  int64  `json:"reserve_available,omitempty"`
	BridgeCapacity    int64  `json:"bridge_capacity,omitempty"`
	BridgeOutstanding int64  `json:"bridge_outstanding,omitempty"`
	Period            int32  `json:"period,omitempty"`
	Operation         string `json:"operation,omitempty"`
	ActorSubject      string `json:"actor_subject,omitempty"`
	ToParticipantID   string `json:"to_participant_id,omitempty"`
}

// PolicyVersionLabel returns the text label used with policy decisions.
func PolicyVersionLabel(policyKey string, version int32) string {
	return fmt.Sprintf("%s@%d", policyKey, version)
}

// Evaluate compiles (or reuses the cached rule) and evaluates one rule against a context.
func (e *Engine) Evaluate(ctx context.Context, key RuleKey, expression string, input *policyv1.EvalContext) (EvalOutcome, error) {
	rule, err := e.CompileRule(key, expression)
	if err != nil {
		return EvalOutcome{}, err
	}
	return e.EvaluateCompiled(ctx, rule, input)
}

// EvaluateCompiled evaluates an already compiled rule against a context and
// returns the boolean decision, input digest/summary, reason code, and timing.
func (e *Engine) EvaluateCompiled(ctx context.Context, rule *CompiledRule, input *policyv1.EvalContext) (EvalOutcome, error) {
	if rule == nil || rule.program == nil {
		return EvalOutcome{}, fmt.Errorf("%w: compiled rule is nil", ErrInvalidInput)
	}
	if err := ctx.Err(); err != nil {
		return EvalOutcome{}, fmt.Errorf("%w: %v", ErrLimitExceeded, err)
	}

	normalized, rawContext, err := normalizeEvalContext(input)
	if err != nil {
		return EvalOutcome{}, err
	}
	if len(rawContext) > e.limits.MaxInputBytes {
		return EvalOutcome{}, fmt.Errorf(
			"%w: input has %d bytes, limit %d",
			ErrLimitExceeded, len(rawContext), e.limits.MaxInputBytes,
		)
	}
	inputDigest := sha256.Sum256(rawContext)
	summary, err := summarizeEvalContext(normalized)
	if err != nil {
		return EvalOutcome{}, err
	}

	evalCtx, cancel := context.WithTimeout(ctx, e.limits.MaxEvalTime)
	defer cancel()
	if err := evalCtx.Err(); err != nil {
		return EvalOutcome{}, fmt.Errorf("%w: %v", ErrLimitExceeded, err)
	}

	start := time.Now()
	mutation := normalized.GetMutation()
	if mutation == nil {
		mutation = &policyv1.EvalMutationContext{}
	}
	actor := normalized.GetActor()
	if actor == nil {
		actor = &policyv1.EvalActorContext{}
	}
	value, details, err := rule.program.ContextEval(evalCtx, map[string]any{
		"pool":      normalized.Pool,
		"quota":     normalized.Quota,
		"liquidity": normalized.Liquidity,
		"clock":     normalized.Clock,
		"mutation":  mutation,
		"actor":     actor,
	})
	duration := time.Since(start)
	if evalCtx.Err() != nil {
		return EvalOutcome{}, fmt.Errorf("%w: evaluation timed out: %v", ErrLimitExceeded, evalCtx.Err())
	}
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "cost limit") {
			return EvalOutcome{}, fmt.Errorf("%w: evaluation cost limit exceeded: %v", ErrLimitExceeded, err)
		}
		return EvalOutcome{}, fmt.Errorf("%w: %v", ErrEvaluationFailed, err)
	}

	result, ok := value.Value().(bool)
	if !ok {
		return EvalOutcome{}, fmt.Errorf("%w: result type %s is not bool", ErrEvaluationFailed, value.Type())
	}
	reasonCode := ReasonCodeRejected
	if result {
		reasonCode = ReasonCodeApproved
	}
	var costUnits uint64
	if details != nil {
		if actual := details.ActualCost(); actual != nil {
			costUnits = *actual
		}
	}

	return EvalOutcome{
		PolicyKey:     rule.PolicyKey,
		Version:       rule.Version,
		Result:        result,
		ReasonCode:    reasonCode,
		InputDigest:   inputDigest[:],
		InputSummary:  summary,
		Duration:      duration,
		CostUnits:     costUnits,
		PolicyVersion: PolicyVersionLabel(rule.PolicyKey, rule.Version),
	}, nil
}

func (e *Engine) compileProgram(expression string) (cel.Program, error) {
	if strings.TrimSpace(expression) == "" {
		return nil, fmt.Errorf("%w: expression is empty", ErrInvalidExpression)
	}
	if len(expression) > e.limits.MaxExpressionBytes {
		return nil, fmt.Errorf(
			"%w: expression has %d bytes, limit %d",
			ErrLimitExceeded, len(expression), e.limits.MaxExpressionBytes,
		)
	}

	ast, issues := e.env.Compile(expression)
	if issues != nil && issues.Err() != nil {
		issueText := issues.Err().Error()
		if strings.Contains(strings.ToLower(issueText), "node limit") ||
			strings.Contains(strings.ToLower(issueText), "expression size") {
			return nil, fmt.Errorf("%w: %s", ErrLimitExceeded, issueText)
		}
		return nil, fmt.Errorf("%w: %s", ErrInvalidExpression, issueText)
	}
	outputType := ast.OutputType()
	if outputType == nil || !outputType.IsExactType(cel.BoolType) {
		typeName := "<nil>"
		if outputType != nil {
			typeName = outputType.String()
		}
		return nil, fmt.Errorf("%w: expression must return bool, got %s", ErrInvalidExpression, typeName)
	}

	program, err := e.env.Program(
		ast,
		cel.EvalOptions(cel.OptOptimize),
		cel.CostLimit(e.limits.MaxCostUnits),
		cel.InterruptCheckFrequency(32),
	)
	if err != nil {
		return nil, fmt.Errorf("%w: build program: %v", ErrInvalidExpression, err)
	}
	return program, nil
}

func normalizeEvalContext(input *policyv1.EvalContext) (*policyv1.EvalContext, []byte, error) {
	if input == nil {
		return nil, nil, fmt.Errorf("%w: context is required", ErrInvalidInput)
	}
	normalized := proto.Clone(input).(*policyv1.EvalContext)
	if normalized.Pool == nil {
		normalized.Pool = &policyv1.EvalPoolContext{}
	}
	if normalized.Quota == nil {
		normalized.Quota = &policyv1.EvalQuotaContext{}
	}
	if normalized.Liquidity == nil {
		normalized.Liquidity = &policyv1.EvalLiquidityContext{}
	}
	if normalized.Clock == nil {
		normalized.Clock = &policyv1.EvalClockContext{}
	}
	raw, err := proto.MarshalOptions{Deterministic: true}.Marshal(normalized)
	if err != nil {
		return nil, nil, fmt.Errorf("%w: encode context: %v", ErrInvalidInput, err)
	}
	return normalized, raw, nil
}

func summarizeEvalContext(ctx *policyv1.EvalContext) (json.RawMessage, error) {
	pool := ctx.GetPool()
	quota := ctx.GetQuota()
	liquidity := ctx.GetLiquidity()
	clock := ctx.GetClock()
	mutation := ctx.GetMutation()
	actor := ctx.GetActor()

	currency := ""
	var scale int32
	if spec := pool.GetCurrency(); spec != nil {
		currency = spec.GetCurrency()
		scale = spec.GetScale()
	}
	summary := evalInputSummary{
		PoolID:            pool.GetPoolId(),
		Currency:          currency,
		Scale:             scale,
		DeliveryStrategy:  pool.GetDeliveryStrategy(),
		AvailablePoolCash: moneyAmount(pool.GetAvailablePoolCash()),
		QuotaID:           quota.GetQuotaId(),
		QuotaState:        quota.GetState(),
		TargetAmount:      moneyAmount(quota.GetTargetAmount()),
		PaidAmount:        moneyAmount(quota.GetPaidAmount()),
		ReserveAvailable:  moneyAmount(liquidity.GetReserveAvailable()),
		BridgeCapacity:    moneyAmount(liquidity.GetBridgeCapacity()),
		BridgeOutstanding: moneyAmount(liquidity.GetBridgeOutstanding()),
		Period:            clock.GetPeriod(),
		Operation:         mutation.GetOperation(),
		ActorSubject:      actor.GetSubject(),
		ToParticipantID:   mutation.GetToParticipantId(),
	}
	raw, err := json.Marshal(summary)
	if err != nil {
		return nil, fmt.Errorf("%w: encode input summary: %v", ErrInvalidInput, err)
	}
	return json.RawMessage(raw), nil
}

func moneyAmount(money *commonv1.Money) int64 {
	if money == nil {
		return 0
	}
	return money.GetAmount()
}
