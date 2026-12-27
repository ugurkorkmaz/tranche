package policy_test

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	policyv1 "github.com/ugurkorkmaz/tranche/internal/contracts/policy/v1"
	"github.com/ugurkorkmaz/tranche/internal/database"
	"github.com/ugurkorkmaz/tranche/internal/policy"
	"github.com/ugurkorkmaz/tranche/internal/pool"
)

func TestPolicyBindingsIntegration(t *testing.T) {
	db, _ := openPolicyTestPool(t)
	ctx := context.Background()

	engine, err := policy.NewEngine(policy.DefaultLimits())
	if err != nil {
		t.Fatalf("create engine: %v", err)
	}
	publicKey, privateKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("generate signing key: %v", err)
	}
	err = database.WithTx(ctx, db, func(tx *database.Tx) error {
		_, err := policy.RegisterSigningKey(ctx, tx, policy.RegisterSigningKeyInput{
			IdempotencyKey: "binding-signing-key",
			ID:             "binding-key",
			Algorithm:      "ed25519",
			PublicKey:      publicKey,
		})
		return err
	})
	if err != nil {
		t.Fatalf("register signing key: %v", err)
	}

	var poolID string
	err = database.WithTx(ctx, db, func(tx *database.Tx) error {
		created, err := pool.CreatePool(ctx, tx, pool.CreatePoolInput{
			IdempotencyKey:   "binding-pool",
			Code:             "BIND-POOL",
			Name:             "Binding pool",
			Currency:         "TRY",
			Scale:            2,
			DeliveryStrategy: pool.DeliveryStrategySequential,
			PolicyVersion:    "compat-v1",
		})
		if err != nil {
			return err
		}
		poolID = created.ID
		return nil
	})
	if err != nil {
		t.Fatalf("create pool: %v", err)
	}

	t.Run("missing binding fails closed", func(t *testing.T) {
		err := database.WithTx(ctx, db, func(tx *database.Tx) error {
			if _, err := policy.GetPolicyBinding(ctx, tx, poolID, policy.OperationAllocation); !errors.Is(err, policy.ErrBindingNotFound) {
				t.Errorf("get missing binding error = %v, want ErrBindingNotFound", err)
			}
			_, err := policy.EvaluateBoundPolicyInCommand(ctx, tx, engine, policy.BoundPolicyEvalInput{
				PoolID:             poolID,
				Operation:          policy.OperationAllocation,
				InputSchemaVersion: policy.ContextSchemaVersionV2,
				Context:            boundEvalContext(poolID, policy.OperationAllocation),
				Actor:              policy.Actor{Subject: "test-actor", Roles: []string{"operator"}},
			})
			if !errors.Is(err, policy.ErrBindingNotFound) {
				t.Errorf("evaluate missing binding error = %v, want ErrBindingNotFound", err)
			}
			return nil
		})
		if err != nil {
			t.Fatalf("missing binding checks: %v", err)
		}
		assertPolicyCount(t, ctx, db, "eval traces after missing binding", 0,
			`SELECT count(*) FROM policy.eval_traces`)
	})

	t.Run("retired bound version fails evaluation", func(t *testing.T) {
		const retiredKey = "binding.retired"
		retiredVersion := createActivePolicyVersion(t, ctx, db, engine, privateKey, "binding-retired", retiredKey, `true`, 1)
		err := database.WithTx(ctx, db, func(tx *database.Tx) error {
			_, err := policy.SetPolicyBinding(ctx, tx, policy.SetPolicyBindingInput{
				IdempotencyKey:  "bind-retired-transfer",
				PoolID:          poolID,
				Operation:       policy.OperationTransfer,
				PolicyVersionID: retiredVersion.ID,
				BoundBy:         "admin-1",
			})
			return err
		})
		if err != nil {
			t.Fatalf("bind transfer policy: %v", err)
		}
		if _, err := db.Exec(ctx, `
			UPDATE policy.policy_versions SET status = 'RETIRED' WHERE id = $1::uuid`,
			retiredVersion.ID); err != nil {
			t.Fatalf("retire policy version: %v", err)
		}
		err = database.WithTx(ctx, db, func(tx *database.Tx) error {
			_, err := policy.EvaluateBoundPolicyInCommand(ctx, tx, engine, policy.BoundPolicyEvalInput{
				PoolID:             poolID,
				Operation:          policy.OperationTransfer,
				InputSchemaVersion: policy.ContextSchemaVersionV2,
				Context:            boundEvalContext(poolID, policy.OperationTransfer),
				Actor:              policy.Actor{Subject: "test-actor", Roles: []string{"operator"}},
			})
			return err
		})
		if !errors.Is(err, policy.ErrPolicyVersionNotEvaluable) {
			t.Fatalf("evaluate retired bound version error = %v, want ErrPolicyVersionNotEvaluable", err)
		}
	})

	t.Run("v1 policy version cannot be bound", func(t *testing.T) {
		const v1Key = "binding.legacy.v1"
		createPolicyWithVersion(t, ctx, db, engine, "binding-v1", v1Key, `true`)
		var version policy.PolicyVersion
		err := database.WithTx(ctx, db, func(tx *database.Tx) error {
			got, err := policy.GetPolicy(ctx, tx, v1Key)
			if err != nil {
				return err
			}
			version = got.Versions[0]
			_, err = policy.ActivatePolicyVersion(ctx, tx, policy.ActivatePolicyVersionInput{
				IdempotencyKey: "binding-v1-activate",
				PolicyKey:      v1Key,
				Version:        version.Version,
				Snapshot: signPolicySnapshot(t, v1Key, version, privateKey, "binding-key",
					time.Date(2030, 2, 1, 0, 0, 0, 0, time.UTC)),
			})
			return err
		})
		if err != nil {
			t.Fatalf("activate legacy v1 policy: %v", err)
		}
		err = database.WithTx(ctx, db, func(tx *database.Tx) error {
			_, err := policy.SetPolicyBinding(ctx, tx, policy.SetPolicyBindingInput{
				IdempotencyKey:  "binding-v1-set",
				PoolID:          poolID,
				Operation:       policy.OperationRevision,
				PolicyVersionID: version.ID,
				BoundBy:         "admin-1",
			})
			return err
		})
		if !errors.Is(err, policy.ErrPolicyVersionNotBindable) {
			t.Fatalf("bind v1 policy version error = %v, want ErrPolicyVersionNotBindable", err)
		}
		assertPolicyCount(t, ctx, db, "bindings after v1 reject", 0,
			`SELECT count(*) FROM policy.policy_bindings WHERE operation = 'REVISION'`)
	})

	t.Run("reject draft version and missing pool", func(t *testing.T) {
		const draftKey = "binding.draft"
		createPolicyWithVersion(t, ctx, db, engine, "binding-draft", draftKey, `true`)
		var draftVersionID string
		err := database.WithTx(ctx, db, func(tx *database.Tx) error {
			got, err := policy.GetPolicy(ctx, tx, draftKey)
			if err != nil {
				return err
			}
			draftVersionID = got.Versions[0].ID
			_, err = policy.SetPolicyBinding(ctx, tx, policy.SetPolicyBindingInput{
				IdempotencyKey:  "bind-draft",
				PoolID:          poolID,
				Operation:       policy.OperationAllocation,
				PolicyVersionID: draftVersionID,
				BoundBy:         "admin-1",
			})
			return err
		})
		if !errors.Is(err, policy.ErrPolicyVersionNotBindable) {
			t.Fatalf("bind draft error = %v, want ErrPolicyVersionNotBindable", err)
		}
		assertPolicyCount(t, ctx, db, "bindings after draft reject", 0,
			`SELECT count(*) FROM policy.policy_bindings WHERE operation = 'ALLOCATION'`)

		err = database.WithTx(ctx, db, func(tx *database.Tx) error {
			_, err := policy.SetPolicyBinding(ctx, tx, policy.SetPolicyBindingInput{
				IdempotencyKey:  "bind-missing-pool",
				PoolID:          "99999999-9999-9999-9999-999999999999",
				Operation:       policy.OperationAllocation,
				PolicyVersionID: "11111111-1111-1111-1111-111111111111",
				BoundBy:         "admin-1",
			})
			return err
		})
		if !errors.Is(err, policy.ErrBindingPoolNotFound) {
			t.Fatalf("bind missing pool error = %v, want ErrBindingPoolNotFound", err)
		}
	})

	t.Run("bind, replay, evaluate, supersede, rebind, audit", func(t *testing.T) {
		const liveKey = "binding.live"
		live1 := createActivePolicyVersion(t, ctx, db, engine, privateKey, "binding-live-p1", liveKey, `true`, 1)

		input := policy.SetPolicyBindingInput{
			IdempotencyKey:  "bind-alloc-live1",
			PoolID:          poolID,
			Operation:       policy.OperationAllocation,
			PolicyVersionID: live1.ID,
			BoundBy:         "admin-1",
		}
		var created policy.PolicyBinding
		err := database.WithTx(ctx, db, func(tx *database.Tx) error {
			var err error
			created, err = policy.SetPolicyBinding(ctx, tx, input)
			return err
		})
		if err != nil {
			t.Fatalf("set binding: %v", err)
		}
		if created.PoolID != poolID || created.Operation != policy.OperationAllocation ||
			created.PolicyVersionID != live1.ID || created.BoundBy != "admin-1" ||
			created.CreatedAt.IsZero() || created.UpdatedAt.IsZero() {
			t.Fatalf("created binding = %+v", created)
		}

		var replay policy.PolicyBinding
		err = database.WithTx(ctx, db, func(tx *database.Tx) error {
			var err error
			replay, err = policy.SetPolicyBinding(ctx, tx, input)
			return err
		})
		if err != nil {
			t.Fatalf("replay set binding: %v", err)
		}
		if !replay.Replayed || replay.PolicyVersionID != live1.ID || !replay.CreatedAt.Equal(created.CreatedAt) {
			t.Errorf("replay binding = %+v, want stored result marked replayed", replay)
		}
		assertPolicyCount(t, ctx, db, "audit rows after bind+replay", 1,
			`SELECT count(*) FROM runtime.audit_logs
			 WHERE action = $1 AND entity_id = $2::uuid AND metadata->>'operation' = 'ALLOCATION'`,
			policy.AuditActionPolicyBindingSet, poolID)

		var auditActor, auditEntityType string
		var metadata []byte
		err = db.QueryRow(ctx, `
			SELECT actor_ref, entity_type, metadata
			FROM runtime.audit_logs
			WHERE action = $1 AND entity_id = $2::uuid AND metadata->>'operation' = 'ALLOCATION'`,
			policy.AuditActionPolicyBindingSet, poolID).Scan(&auditActor, &auditEntityType, &metadata)
		if err != nil {
			t.Fatalf("query binding audit row: %v", err)
		}
		var auditMeta struct {
			PoolID          string `json:"pool_id"`
			Operation       string `json:"operation"`
			PolicyVersionID string `json:"policy_version_id"`
		}
		if err := json.Unmarshal(metadata, &auditMeta); err != nil {
			t.Fatalf("decode audit metadata: %v", err)
		}
		if auditActor != "admin-1" || auditEntityType != "policy_binding" ||
			auditMeta.PoolID != poolID || auditMeta.Operation != policy.OperationAllocation ||
			auditMeta.PolicyVersionID != live1.ID {
			t.Errorf("audit row = %s/%s/%+v", auditActor, auditEntityType, auditMeta)
		}

		// Activate live2; live1 becomes SUPERSEDED while still pinned.
		live2 := createActivePolicyVersion(t, ctx, db, engine, privateKey, "binding-live-p2", liveKey, `false`, 2)

		var eval policy.EvalResult
		err = database.WithTx(ctx, db, func(tx *database.Tx) error {
			var err error
			eval, err = policy.EvaluateBoundPolicyInCommand(ctx, tx, engine, policy.BoundPolicyEvalInput{
				PoolID:             poolID,
				Operation:          policy.OperationAllocation,
				InputSchemaVersion: policy.ContextSchemaVersionV2,
				Context:            boundEvalContext(poolID, policy.OperationAllocation),
				Actor:              policy.Actor{Subject: "test-actor", Roles: []string{"operator"}},
			})
			return err
		})
		if err != nil {
			t.Fatalf("evaluate pinned superseded policy: %v", err)
		}
		if !eval.Result || eval.PolicyVersion != policy.PolicyVersionLabel(liveKey, 1) {
			t.Errorf("pinned eval = %+v, want live@1 approved from signed snapshot", eval)
		}

		// Binding to the now-current ACTIVE version takes over on rebind.
		var rebound policy.PolicyBinding
		err = database.WithTx(ctx, db, func(tx *database.Tx) error {
			var err error
			rebound, err = policy.SetPolicyBinding(ctx, tx, policy.SetPolicyBindingInput{
				IdempotencyKey:  "bind-alloc-live2",
				PoolID:          poolID,
				Operation:       policy.OperationAllocation,
				PolicyVersionID: live2.ID,
				BoundBy:         "admin-2",
			})
			return err
		})
		if err != nil {
			t.Fatalf("rebind to live2: %v", err)
		}
		if rebound.CreatedAt != created.CreatedAt || rebound.BoundBy != "admin-2" ||
			rebound.PolicyVersionID != live2.ID || !rebound.UpdatedAt.After(created.UpdatedAt) {
			t.Errorf("rebound = %+v, created = %+v", rebound, created)
		}
		assertPolicyCount(t, ctx, db, "bindings after rebind", 1,
			`SELECT count(*) FROM policy.policy_bindings WHERE operation = 'ALLOCATION'`)

		err = database.WithTx(ctx, db, func(tx *database.Tx) error {
			var err error
			eval, err = policy.EvaluateBoundPolicyInCommand(ctx, tx, engine, policy.BoundPolicyEvalInput{
				PoolID:             poolID,
				Operation:          policy.OperationAllocation,
				InputSchemaVersion: policy.ContextSchemaVersionV2,
				Context:            boundEvalContext(poolID, policy.OperationAllocation),
				Actor:              policy.Actor{Subject: "test-actor", Roles: []string{"operator"}},
			})
			return err
		})
		if err != nil {
			t.Fatalf("evaluate rebound live2: %v", err)
		}
		if eval.Result || eval.PolicyVersion != policy.PolicyVersionLabel(liveKey, 2) {
			t.Errorf("rebound eval = %+v, want live@2 rejected", eval)
		}

		// Binding directly to a SUPERSEDED version is rejected.
		err = database.WithTx(ctx, db, func(tx *database.Tx) error {
			_, err := policy.SetPolicyBinding(ctx, tx, policy.SetPolicyBindingInput{
				IdempotencyKey:  "bind-alloc-superseded",
				PoolID:          poolID,
				Operation:       policy.OperationAllocation,
				PolicyVersionID: live1.ID,
				BoundBy:         "admin-3",
			})
			return err
		})
		if !errors.Is(err, policy.ErrPolicyVersionNotBindable) {
			t.Fatalf("bind superseded error = %v, want ErrPolicyVersionNotBindable", err)
		}

		var got policy.PolicyBinding
		var list []policy.PolicyBinding
		err = database.WithTx(ctx, db, func(tx *database.Tx) error {
			var err error
			got, err = policy.GetPolicyBinding(ctx, tx, poolID, policy.OperationAllocation)
			if err != nil {
				return err
			}
			list, err = policy.ListPolicyBindings(ctx, tx, policy.ListPolicyBindingsInput{
				PoolID:    poolID,
				Operation: policy.OperationAllocation,
			})
			return err
		})
		if err != nil {
			t.Fatalf("get/list bindings: %v", err)
		}
		if got.PolicyVersionID != live2.ID || got.BoundBy != "admin-2" ||
			len(list) != 1 || list[0].PolicyVersionID != live2.ID {
			t.Errorf("got = %+v, list = %+v", got, list)
		}
		assertPolicyCount(t, ctx, db, "audit rows after rebind", 2,
			`SELECT count(*) FROM runtime.audit_logs
			 WHERE action = $1 AND entity_id = $2::uuid AND metadata->>'operation' = 'ALLOCATION'`,
			policy.AuditActionPolicyBindingSet, poolID)
	})
}

func createActivePolicyVersion(
	t *testing.T,
	ctx context.Context,
	db *pgxpool.Pool,
	engine *policy.Engine,
	privateKey ed25519.PrivateKey,
	prefix, policyKey, expression string,
	version int32,
) policy.PolicyVersion {
	t.Helper()
	err := database.WithTx(ctx, db, func(tx *database.Tx) error {
		if version == 1 {
			if _, err := policy.CreatePolicy(ctx, tx, policy.CreatePolicyInput{
				IdempotencyKey: prefix + "-policy",
				PolicyKey:      policyKey,
				Name:           "Binding test policy",
			}); err != nil {
				return err
			}
		}
		_, err := policy.CreatePolicyVersion(ctx, tx, engine, policy.CreatePolicyVersionInput{
			IdempotencyKey:     prefix + "-version",
			PolicyKey:          policyKey,
			Version:            version,
			Expression:         expression,
			InputSchemaVersion: policy.ContextSchemaVersionV2,
		})
		return err
	})
	if err != nil {
		t.Fatalf("create policy version %s@%d: %v", policyKey, version, err)
	}
	var stored policy.PolicyVersion
	err = database.WithTx(ctx, db, func(tx *database.Tx) error {
		got, err := policy.GetPolicy(ctx, tx, policyKey)
		if err != nil {
			return err
		}
		for _, candidate := range got.Versions {
			if candidate.Version == version {
				stored = candidate
			}
		}
		signedAt := time.Date(2030, 1, int(version), 0, 0, 0, 0, time.UTC)
		_, err = policy.ActivatePolicyVersion(ctx, tx, policy.ActivatePolicyVersionInput{
			IdempotencyKey: prefix + "-activate",
			PolicyKey:      policyKey,
			Version:        version,
			Snapshot:       signPolicySnapshot(t, policyKey, stored, privateKey, "binding-key", signedAt),
		})
		return err
	})
	if err != nil {
		t.Fatalf("activate policy version %s@%d: %v", policyKey, version, err)
	}
	return stored
}

func boundEvalContext(poolID, operation string) *policyv1.EvalContext {
	ctx := baseEvalContext()
	ctx.Pool.PoolId = poolID
	ctx.Quota.PoolId = poolID
	ctx.Mutation = &policyv1.EvalMutationContext{Operation: operation}
	ctx.Actor = &policyv1.EvalActorContext{Subject: "test-actor", Roles: []string{"operator"}}
	return ctx
}
