package collateral_test

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ugurkorkmaz/tranche/internal/policy"
	"github.com/ugurkorkmaz/tranche/internal/testutil"
)

var gateTestActor = policy.Actor{Subject: "gate-test", Roles: []string{"operator"}}

func bindGateTestPolicy(t *testing.T, ctx context.Context, db *pgxpool.Pool, engine *policy.Engine, poolID string, operations ...string) {
	t.Helper()
	testutil.BindPolicy(t, ctx, db, engine, testutil.PolicyFixture{
		PolicyKey:    "gate.fixture",
		SigningKeyID: "gate-fixture-key",
		Name:         "Gate fixture policy",
		Expression:   `actor.subject != "" && mutation.operation == "TRANSFER"`,
		PoolID:       poolID,
		Operations:   operations,
		RegisterKey:  "gate-fixture-register",
		CreateKey:    "gate-fixture-create",
		VersionKey:   "gate-fixture-version",
		ActivateKey:  "gate-fixture-activate",
		BindKey:      func(operation string) string { return "gate-fixture-bind-" + operation },
		BoundBy:      "gate-admin",
	})
}
