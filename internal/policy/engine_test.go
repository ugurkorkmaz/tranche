package policy_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"google.golang.org/protobuf/types/known/timestamppb"

	commonv1 "github.com/ugurkorkmaz/tranche/internal/contracts/common/v1"
	policyv1 "github.com/ugurkorkmaz/tranche/internal/contracts/policy/v1"
	"github.com/ugurkorkmaz/tranche/internal/policy"
)

func TestRuleFixtures(t *testing.T) {
	engine, err := policy.NewEngine(policy.DefaultLimits())
	if err != nil {
		t.Fatalf("create engine: %v", err)
	}

	rules := []struct {
		name       string
		key        string
		version    int32
		expression string
		mutate     func(*policyv1.EvalContext)
		want       bool
	}{
		{
			name:       "delivery_savings_ratio",
			key:        "delivery.savings_ratio",
			version:    1,
			expression: `quota.paid_amount.amount * 2 >= quota.target_amount.amount && quota.state == "ACTIVE"`,
			want:       true,
		},
		{
			name:       "delivery_liquidity_waterfall",
			key:        "delivery.liquidity_waterfall",
			version:    1,
			expression: `liquidity.reserve_available.amount + liquidity.bridge_capacity.amount - liquidity.bridge_outstanding.amount >= pool.available_pool_cash.amount`,
			want:       true,
		},
		{
			name:       "early_exit_allowed",
			key:        "exit.early_exit_allowed",
			version:    1,
			expression: `quota.paid_amount.amount > 0 && quota.target_period >= clock.period && quota.state != "DELINQUENT"`,
			want:       true,
		},
		{
			name:       "transfer_eligible",
			key:        "transfer.eligible",
			version:    1,
			expression: `quota.state == "DELIVERED" && pool.delivery_strategy == "SEQUENTIAL"`,
			mutate: func(ctx *policyv1.EvalContext) {
				ctx.Quota.State = "DELIVERED"
				ctx.Pool.DeliveryStrategy = "SEQUENTIAL"
			},
			want: true,
		},
		{
			name:       "revision_target_cap",
			key:        "revision.target_cap",
			version:    2,
			expression: `quota.target_amount.amount <= 200000 && quota.installment_count >= 1`,
			want:       true,
		},
		{
			name:       "default_escalation",
			key:        "default.escalation",
			version:    1,
			expression: `quota.state == "DELINQUENT" && quota.paid_amount.amount < quota.target_amount.amount`,
			mutate: func(ctx *policyv1.EvalContext) {
				ctx.Quota.State = "DELINQUENT"
			},
			want: true,
		},
		{
			name:       "delivery_window_open",
			key:        "delivery.window_open",
			version:    1,
			expression: `clock.now < timestamp("2030-01-01T00:00:00Z")`,
			want:       true,
		},
		{
			name:       "default_rejects_active_quota",
			key:        "default.rejects_active_quota",
			version:    1,
			expression: `quota.state == "DELINQUENT"`,
			want:       false,
		},
	}

	for _, rule := range rules {
		t.Run(rule.name, func(t *testing.T) {
			input := baseEvalContext()
			if rule.mutate != nil {
				rule.mutate(input)
			}
			key := policy.RuleKey{
				PolicyKey: rule.key,
				Version:   rule.version,
			}
			outcome, err := engine.Evaluate(context.Background(), key, rule.expression, input)
			if err != nil {
				t.Fatalf("evaluate %s: %v", rule.name, err)
			}
			if outcome.Result != rule.want {
				t.Errorf("result = %v, want %v", outcome.Result, rule.want)
			}
			wantReason := policy.ReasonCodeRejected
			if rule.want {
				wantReason = policy.ReasonCodeApproved
			}
			if outcome.ReasonCode != wantReason {
				t.Errorf("reason_code = %s, want %s", outcome.ReasonCode, wantReason)
			}
			if outcome.PolicyVersion != policy.PolicyVersionLabel(rule.key, rule.version) {
				t.Errorf("policy_version = %q, want %q",
					outcome.PolicyVersion, policy.PolicyVersionLabel(rule.key, rule.version))
			}
			if len(outcome.InputDigest) != 32 {
				t.Errorf("input digest len = %d, want 32", len(outcome.InputDigest))
			}
			var summary map[string]any
			if err := json.Unmarshal(outcome.InputSummary, &summary); err != nil {
				t.Errorf("decode input summary: %v", err)
			}
			if summary["pool_id"] == nil || summary["quota_id"] == nil {
				t.Errorf("input summary missing ids: %v", summary)
			}
			if outcome.Duration < 0 {
				t.Errorf("duration = %s, want non-negative", outcome.Duration)
			}
		})
	}
}

func TestInvalidExpressions(t *testing.T) {
	engine, err := policy.NewEngine(policy.DefaultLimits())
	if err != nil {
		t.Fatalf("create engine: %v", err)
	}

	cases := []struct {
		name       string
		expression string
	}{
		{name: "syntax_error", expression: `quota.state ==`},
		{name: "type_error", expression: `quota.target_amount.amount + "x"`},
		{name: "unknown_variable", expression: `missing.value > 0`},
		{name: "unknown_random_function", expression: `random() > 0`},
		{name: "unknown_io_function", expression: `file("/etc/passwd") != ""`},
		{name: "non_bool_result", expression: `quota.target_amount.amount`},
		{name: "empty", expression: `   `},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := engine.ValidateExpression(tc.expression)
			if err == nil {
				t.Fatal("expected invalid CEL error")
			}
			if !errors.Is(err, policy.ErrInvalidExpression) {
				t.Fatalf("error = %v, want ErrInvalidExpression", err)
			}
		})
	}
	if got := engine.CachedRuleCount(); got != 0 {
		t.Errorf("cached rules after invalid expressions = %d, want 0", got)
	}
}

func TestCompiledRuleCache(t *testing.T) {
	engine, err := policy.NewEngine(policy.DefaultLimits())
	if err != nil {
		t.Fatalf("create engine: %v", err)
	}

	key := policy.RuleKey{PolicyKey: "cache.rule", Version: 1, Checksum: []byte("rule-checksum")}
	first, err := engine.CompileRule(key, `quota.state == "ACTIVE"`)
	if err != nil {
		t.Fatalf("compile first: %v", err)
	}
	second, err := engine.CompileRule(key, `quota.state == "ACTIVE"`)
	if err != nil {
		t.Fatalf("compile second: %v", err)
	}
	if first != second {
		t.Error("same rule key did not return the cached rule")
	}
	if got := engine.CachedRuleCount(); got != 1 {
		t.Errorf("cached rules = %d, want 1", got)
	}

	newVersion, err := engine.CompileRule(
		policy.RuleKey{PolicyKey: "cache.rule", Version: 2, Checksum: []byte("rule-checksum")},
		`quota.state == "ACTIVE"`,
	)
	if err != nil {
		t.Fatalf("compile new version: %v", err)
	}
	if newVersion == first {
		t.Error("new version reused old compiled rule")
	}
	if got := engine.CachedRuleCount(); got != 2 {
		t.Errorf("cached rules = %d, want 2", got)
	}

	if _, err := engine.CompileRule(key, `quota.state == "DELINQUENT"`); !errors.Is(err, policy.ErrInvalidInput) {
		t.Fatalf("changed expression error = %v, want ErrInvalidInput", err)
	}
}

func TestEngineLimits(t *testing.T) {
	defaults := policy.DefaultLimits()
	if err := defaults.Validate(); err != nil {
		t.Fatalf("default limits invalid: %v", err)
	}

	invalidCases := []policy.Limits{
		{MaxASTNodes: 1, MaxInputBytes: 1, MaxEvalTime: time.Second, MaxCostUnits: 1},
		{MaxExpressionBytes: 1, MaxInputBytes: 1, MaxEvalTime: time.Second, MaxCostUnits: 1},
		{MaxExpressionBytes: 1, MaxASTNodes: 1, MaxEvalTime: time.Second, MaxCostUnits: 1},
		{MaxExpressionBytes: 1, MaxASTNodes: 1, MaxInputBytes: 1, MaxCostUnits: 1},
		{MaxExpressionBytes: 1, MaxASTNodes: 1, MaxInputBytes: 1, MaxEvalTime: time.Second},
	}
	for _, limits := range invalidCases {
		if _, err := policy.NewEngine(limits); err == nil {
			t.Errorf("invalid limits %+v accepted", limits)
		}
	}

	t.Run("expression_bytes", func(t *testing.T) {
		limits := defaults
		limits.MaxExpressionBytes = 20
		engine, err := policy.NewEngine(limits)
		if err != nil {
			t.Fatalf("create engine: %v", err)
		}
		err = engine.ValidateExpression(`true && true && true && true && true`)
		if !errors.Is(err, policy.ErrLimitExceeded) {
			t.Fatalf("error = %v, want ErrLimitExceeded", err)
		}
	})

	t.Run("ast_nodes", func(t *testing.T) {
		limits := defaults
		limits.MaxASTNodes = 3
		engine, err := policy.NewEngine(limits)
		if err != nil {
			t.Fatalf("create engine: %v", err)
		}
		err = engine.ValidateExpression(`true && true && true && true && true`)
		if err == nil {
			t.Fatal("expression over AST node limit succeeded")
		}
	})

	t.Run("input_bytes", func(t *testing.T) {
		limits := defaults
		limits.MaxInputBytes = 100
		engine, err := policy.NewEngine(limits)
		if err != nil {
			t.Fatalf("create engine: %v", err)
		}
		input := baseEvalContext()
		input.Pool.PoolId = strings.Repeat("x", 200)
		_, err = engine.Evaluate(context.Background(), policy.RuleKey{PolicyKey: "limit.input", Version: 1}, `pool.pool_id == ""`, input)
		if !errors.Is(err, policy.ErrLimitExceeded) {
			t.Fatalf("error = %v, want ErrLimitExceeded", err)
		}
	})

	t.Run("cost_units", func(t *testing.T) {
		limits := defaults
		limits.MaxCostUnits = 1
		engine, err := policy.NewEngine(limits)
		if err != nil {
			t.Fatalf("create engine: %v", err)
		}
		_, err = engine.Evaluate(
			context.Background(),
			policy.RuleKey{PolicyKey: "limit.cost", Version: 1},
			`[1, 2, 3, 4, 5].all(x, x > 0)`,
			baseEvalContext(),
		)
		if !errors.Is(err, policy.ErrLimitExceeded) {
			t.Fatalf("error = %v, want ErrLimitExceeded", err)
		}
	})

	t.Run("eval_time", func(t *testing.T) {
		limits := defaults
		limits.MaxEvalTime = time.Nanosecond
		engine, err := policy.NewEngine(limits)
		if err != nil {
			t.Fatalf("create engine: %v", err)
		}
		_, err = engine.Evaluate(
			context.Background(),
			policy.RuleKey{PolicyKey: "limit.time", Version: 1},
			`[1, 2, 3, 4, 5].all(x, x > 0)`,
			baseEvalContext(),
		)
		if !errors.Is(err, policy.ErrLimitExceeded) {
			t.Fatalf("error = %v, want ErrLimitExceeded", err)
		}
	})
}

func baseEvalContext() *policyv1.EvalContext {
	return &policyv1.EvalContext{
		Pool: &policyv1.EvalPoolContext{
			PoolId: "11111111-1111-1111-1111-111111111111",
			Currency: &commonv1.CurrencySpec{
				Currency: "TRY",
				Scale:    2,
			},
			DeliveryStrategy: "LOTTERY",
			AvailablePoolCash: &commonv1.Money{
				Currency: "TRY",
				Amount:   40000,
				Scale:    2,
			},
		},
		Quota: &policyv1.EvalQuotaContext{
			QuotaId:       "22222222-2222-2222-2222-222222222222",
			PoolId:        "11111111-1111-1111-1111-111111111111",
			ParticipantId: "33333333-3333-3333-3333-333333333333",
			State:         "ACTIVE",
			TargetAmount: &commonv1.Money{
				Currency: "TRY",
				Amount:   100000,
				Scale:    2,
			},
			PaidAmount: &commonv1.Money{
				Currency: "TRY",
				Amount:   60000,
				Scale:    2,
			},
			InstallmentAmount: &commonv1.Money{
				Currency: "TRY",
				Amount:   10000,
				Scale:    2,
			},
			InstallmentCount: 10,
			TargetPeriod:     10,
		},
		Liquidity: &policyv1.EvalLiquidityContext{
			ReserveAvailable: &commonv1.Money{
				Currency: "TRY",
				Amount:   15000,
				Scale:    2,
			},
			BridgeCapacity: &commonv1.Money{
				Currency: "TRY",
				Amount:   30000,
				Scale:    2,
			},
			BridgeOutstanding: &commonv1.Money{
				Currency: "TRY",
				Amount:   5000,
				Scale:    2,
			},
		},
		Clock: &policyv1.EvalClockContext{
			Now:    timestamppb.New(time.Date(2029, 12, 31, 12, 0, 0, 0, time.UTC)),
			Period: 3,
		},
	}
}
