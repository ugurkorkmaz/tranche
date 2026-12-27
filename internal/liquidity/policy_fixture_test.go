package liquidity_test

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ugurkorkmaz/tranche/internal/policy"
	"github.com/ugurkorkmaz/tranche/internal/testutil"
)

var waterfallTestActor = policy.Actor{Subject: "waterfall-test", Roles: []string{"operator"}}

func bindWaterfallAllocationPolicy(t *testing.T, ctx context.Context, db *pgxpool.Pool, engine *policy.Engine, poolID string, policyKey string) {
	t.Helper()
	testutil.BindPolicy(t, ctx, db, engine, testutil.PolicyFixture{
		PolicyKey:    policyKey,
		SigningKeyID: policyKey + "-key",
		Name:         "Waterfall fixture policy",
		Expression:   `actor.subject != "" && mutation.operation == "ALLOCATION"`,
		PoolID:       poolID,
		Operations:   []string{policy.OperationAllocation},
		RegisterKey:  "wf-fixture-register-" + policyKey,
		CreateKey:    "wf-fixture-create-" + policyKey,
		VersionKey:   "wf-fixture-version-" + policyKey,
		ActivateKey:  "wf-fixture-activate-" + policyKey,
		BindKey:      func(string) string { return "wf-fixture-bind-" + policyKey },
		BoundBy:      "wf-admin",
	})
}
