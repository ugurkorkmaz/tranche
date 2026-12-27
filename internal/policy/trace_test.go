package policy_test

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"

	policyv1 "github.com/ugurkorkmaz/tranche/internal/contracts/policy/v1"
	"github.com/ugurkorkmaz/tranche/internal/database"
	"github.com/ugurkorkmaz/tranche/internal/policy"
)

func TestListEvalTraces(t *testing.T) {
	pool, _ := openPolicyTestPool(t)
	ctx := context.Background()
	engine, err := policy.NewEngine(policy.DefaultLimits())
	if err != nil {
		t.Fatalf("create engine: %v", err)
	}
	publicKey, privateKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("generate signing key: %v", err)
	}
	const (
		keyID      = "trace-key-1"
		policyKey  = "trace.policy"
		expression = `quota.state == "ACTIVE"`
	)
	if err := database.WithTx(ctx, pool, func(tx *database.Tx) error {
		_, err := policy.RegisterSigningKey(ctx, tx, policy.RegisterSigningKeyInput{
			IdempotencyKey: "trace-signing-key",
			ID:             keyID,
			Algorithm:      "ed25519",
			PublicKey:      publicKey,
		})
		return err
	}); err != nil {
		t.Fatalf("register signing key: %v", err)
	}
	createPolicyWithVersion(t, ctx, pool, engine, "trace", policyKey, expression)
	var version policy.PolicyVersion
	if err := database.WithTx(ctx, pool, func(tx *database.Tx) error {
		result, err := policy.GetPolicy(ctx, tx, policyKey)
		if err != nil {
			return err
		}
		version = result.Versions[0]
		return nil
	}); err != nil {
		t.Fatalf("get policy: %v", err)
	}
	snapshot := signPolicySnapshot(
		t, policyKey, version, privateKey, keyID,
		time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC),
	)
	if err := database.WithTx(ctx, pool, func(tx *database.Tx) error {
		_, err := policy.ActivatePolicyVersion(ctx, tx, policy.ActivatePolicyVersionInput{
			IdempotencyKey: "trace-activate",
			PolicyKey:      policyKey,
			Version:        version.Version,
			Snapshot:       snapshot,
		})
		return err
	}); err != nil {
		t.Fatalf("activate policy version: %v", err)
	}

	approvedContext := proto.Clone(baseEvalContext()).(*policyv1.EvalContext)
	rejectedContext := proto.Clone(baseEvalContext()).(*policyv1.EvalContext)
	rejectedContext.Quota.State = "DELIVERED"
	evalInputs := []policy.EvalInput{
		{
			IdempotencyKey:     "trace-eval-1",
			PolicyKey:          policyKey,
			Version:            version.Version,
			InputSchemaVersion: policy.ContextSchemaVersion,
			Context:            approvedContext,
		},
		{
			IdempotencyKey:     "trace-eval-2",
			PolicyKey:          policyKey,
			Version:            version.Version,
			InputSchemaVersion: policy.ContextSchemaVersion,
			Context:            rejectedContext,
		},
	}
	traceIDs := make([]string, 0, len(evalInputs))
	for i, input := range evalInputs {
		var result policy.EvalResult
		if err := database.WithTx(ctx, pool, func(tx *database.Tx) error {
			var err error
			result, err = policy.EvaluatePolicy(ctx, tx, engine, input)
			return err
		}); err != nil {
			t.Fatalf("eval %d: %v", i, err)
		}
		traceIDs = append(traceIDs, result.TraceID)
	}
	// Replaying the first evaluation must not add another trace row.
	if err := database.WithTx(ctx, pool, func(tx *database.Tx) error {
		_, err := policy.EvaluatePolicy(ctx, tx, engine, evalInputs[0])
		return err
	}); err != nil {
		t.Fatalf("replay eval: %v", err)
	}
	assertPolicyCount(t, ctx, pool, "eval traces", 2, `SELECT count(*) FROM policy.eval_traces`)

	list := func(input policy.ListEvalTracesInput) []policy.EvalTrace {
		t.Helper()
		var traces []policy.EvalTrace
		if err := database.WithTx(ctx, pool, func(tx *database.Tx) error {
			var err error
			traces, err = policy.ListEvalTraces(ctx, tx, input)
			return err
		}); err != nil {
			t.Fatalf("list eval traces: %v", err)
		}
		return traces
	}

	all := list(policy.ListEvalTracesInput{})
	if len(all) != 2 {
		t.Fatalf("all traces len = %d, want 2", len(all))
	}
	seen := map[string]policy.EvalTrace{}
	for _, trace := range all {
		seen[trace.ID] = trace
	}
	for _, id := range traceIDs {
		if _, ok := seen[id]; !ok {
			t.Errorf("trace %s missing from list", id)
		}
	}
	approved := seen[traceIDs[0]]
	if approved.PolicyKey != policyKey || approved.PolicyVersion != 1 ||
		approved.ReasonCode != policy.ReasonCodeApproved || len(approved.InputDigest) == 0 ||
		approved.SnapshotID == "" || approved.DurationUs < 0 || approved.CreatedAt.IsZero() {
		t.Errorf("approved trace = %+v", approved)
	}
	var result map[string]any
	if err := json.Unmarshal(approved.Result, &result); err != nil || result["result"] != true {
		t.Errorf("approved trace result = %s err=%v", approved.Result, err)
	}
	if !json.Valid(approved.InputSummary) {
		t.Errorf("approved input summary = %s, want JSON", approved.InputSummary)
	}
	rejected := seen[traceIDs[1]]
	if rejected.ReasonCode != policy.ReasonCodeRejected {
		t.Errorf("rejected trace = %+v", rejected)
	}

	if got := list(policy.ListEvalTracesInput{PolicyKey: policyKey}); len(got) != 2 {
		t.Errorf("policy key filter len = %d, want 2", len(got))
	}
	if got := list(policy.ListEvalTracesInput{PolicyKey: "missing"}); len(got) != 0 {
		t.Errorf("missing policy filter = %+v, want empty", got)
	}
	if got := list(policy.ListEvalTracesInput{PolicyVersion: 1}); len(got) != 2 {
		t.Errorf("version filter len = %d, want 2", len(got))
	}
	if got := list(policy.ListEvalTracesInput{PolicyVersion: 2}); len(got) != 0 {
		t.Errorf("version 2 filter = %+v, want empty", got)
	}
	if got := list(policy.ListEvalTracesInput{ReasonCode: policy.ReasonCodeApproved}); len(got) != 1 || got[0].ID != traceIDs[0] {
		t.Errorf("approved filter = %+v", got)
	}
	if got := list(policy.ListEvalTracesInput{PolicyKey: policyKey, ReasonCode: policy.ReasonCodeRejected}); len(got) != 1 || got[0].ID != traceIDs[1] {
		t.Errorf("combined filter = %+v", got)
	}

	err = database.WithTx(ctx, pool, func(tx *database.Tx) error {
		_, err := policy.ListEvalTraces(ctx, tx, policy.ListEvalTracesInput{PolicyVersion: -1})
		return err
	})
	if !errors.Is(err, policy.ErrInvalidInput) {
		t.Fatalf("negative version error = %v, want ErrInvalidInput", err)
	}
	err = database.WithTx(ctx, pool, func(tx *database.Tx) error {
		_, err := policy.ListEvalTraces(ctx, tx, policy.ListEvalTracesInput{ReasonCode: "LOTTERY_DRAW"})
		return err
	})
	if !errors.Is(err, policy.ErrInvalidInput) {
		t.Fatalf("invalid reason error = %v, want ErrInvalidInput", err)
	}
	if _, err := policy.ListEvalTraces(ctx, nil, policy.ListEvalTracesInput{}); !errors.Is(err, policy.ErrInvalidInput) {
		t.Fatalf("nil tx error = %v, want ErrInvalidInput", err)
	}
}
