package pool_test

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ugurkorkmaz/tranche/internal/policy"
	"github.com/ugurkorkmaz/tranche/internal/testutil"
)

var testPoolActor = policy.Actor{Subject: "test-actor", Roles: []string{"operator"}}

func bindPoolTestPolicy(
	t *testing.T,
	ctx context.Context,
	db *pgxpool.Pool,
	engine *policy.Engine,
	poolID, policyKey, expression string,
	operations ...string,
) string {
	t.Helper()
	version := testutil.BindPolicy(t, ctx, db, engine, testutil.PolicyFixture{
		PolicyKey:    policyKey,
		SigningKeyID: policyKey + "-key",
		Name:         "Fixture policy " + policyKey,
		Expression:   expression,
		PoolID:       poolID,
		Operations:   operations,
		RegisterKey:  "fixture-register-" + policyKey,
		CreateKey:    "fixture-create-" + policyKey,
		VersionKey:   "fixture-version-" + policyKey,
		ActivateKey:  "fixture-activate-" + policyKey,
		BindKey:      func(operation string) string { return "fixture-bind-" + policyKey + "-" + operation },
		BoundBy:      "test-admin",
	})
	return policy.PolicyVersionLabel(policyKey, version.Version)
}
