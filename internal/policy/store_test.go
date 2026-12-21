package policy_test

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ugurkorkmaz/tranche/internal/database"
	"github.com/ugurkorkmaz/tranche/internal/ledger"
	"github.com/ugurkorkmaz/tranche/internal/policy"
)

func TestPolicyEngineIntegration(t *testing.T) {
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
		keyID     = "policy-key-1"
		policyKey = "delivery.savings_ratio"
	)

	t.Run("register signing key", func(t *testing.T) {
		input := policy.RegisterSigningKeyInput{
			IdempotencyKey: "signing-key-1",
			ID:             keyID,
			Algorithm:      "ed25519",
			PublicKey:      publicKey,
		}
		var created policy.SigningKey
		err := database.WithTx(ctx, pool, func(tx *database.Tx) error {
			var err error
			created, err = policy.RegisterSigningKey(ctx, tx, input)
			return err
		})
		if err != nil {
			t.Fatalf("register signing key: %v", err)
		}
		if created.ID != keyID || created.Status != "ACTIVE" || created.Replayed {
			t.Fatalf("created key = %+v, want active fresh key", created)
		}
		var replay policy.SigningKey
		err = database.WithTx(ctx, pool, func(tx *database.Tx) error {
			var err error
			replay, err = policy.RegisterSigningKey(ctx, tx, input)
			return err
		})
		if err != nil {
			t.Fatalf("replay signing key: %v", err)
		}
		if !replay.Replayed || replay.ID != created.ID {
			t.Errorf("replay key = %+v, want same key marked replayed", replay)
		}

		badAlgorithm := input
		badAlgorithm.IdempotencyKey = "signing-key-bad-alg"
		badAlgorithm.ID = "policy-key-bad"
		badAlgorithm.Algorithm = "rsa"
		err = database.WithTx(ctx, pool, func(tx *database.Tx) error {
			_, err := policy.RegisterSigningKey(ctx, tx, badAlgorithm)
			return err
		})
		if !errors.Is(err, policy.ErrUnsupportedAlgorithm) {
			t.Fatalf("bad algorithm error = %v, want ErrUnsupportedAlgorithm", err)
		}

		duplicate := input
		duplicate.IdempotencyKey = "signing-key-duplicate"
		err = database.WithTx(ctx, pool, func(tx *database.Tx) error {
			_, err := policy.RegisterSigningKey(ctx, tx, duplicate)
			return err
		})
		if !errors.Is(err, policy.ErrSigningKeyExists) {
			t.Fatalf("duplicate key error = %v, want ErrSigningKeyExists", err)
		}
	})

	t.Run("create policy and reject invalid CEL before storage", func(t *testing.T) {
		var created policy.Policy
		err := database.WithTx(ctx, pool, func(tx *database.Tx) error {
			var err error
			created, err = policy.CreatePolicy(ctx, tx, policy.CreatePolicyInput{
				IdempotencyKey: "policy-create-1",
				PolicyKey:      policyKey,
				Name:           "Delivery savings ratio",
				Description:    "Checks savings ratio for delivery eligibility",
			})
			return err
		})
		if err != nil {
			t.Fatalf("create policy: %v", err)
		}
		if created.ID == "" || created.PolicyKey != policyKey || created.Status != "DRAFT" {
			t.Fatalf("created policy = %+v, want draft policy", created)
		}

		invalid := policy.CreatePolicyVersionInput{
			IdempotencyKey:     "version-invalid",
			PolicyKey:          policyKey,
			Expression:         `quota.state ==`,
			InputSchemaVersion: policy.ContextSchemaVersion,
		}
		err = database.WithTx(ctx, pool, func(tx *database.Tx) error {
			_, err := policy.CreatePolicyVersion(ctx, tx, engine, invalid)
			return err
		})
		if !errors.Is(err, policy.ErrInvalidExpression) {
			t.Fatalf("invalid CEL error = %v, want ErrInvalidExpression", err)
		}
		assertPolicyCount(t, ctx, pool, "policy versions after invalid CEL", 0,
			`SELECT count(*) FROM policy.policy_versions WHERE policy_id = $1::uuid`, created.ID)
		assertPolicyCount(t, ctx, pool, "idempotency key after invalid CEL", 0,
			`SELECT count(*) FROM ledger.idempotency_keys WHERE scope = $1 AND idempotency_key = $2`,
			policy.ScopeCreatePolicyVersion, "version-invalid")
	})

	firstExpression := `quota.paid_amount.amount * 2 >= quota.target_amount.amount && quota.state == "ACTIVE"`
	secondExpression := `quota.paid_amount.amount >= quota.target_amount.amount && quota.state == "ACTIVE"`

	var version1, version2 policy.PolicyVersion
	t.Run("create versions", func(t *testing.T) {
		input := policy.CreatePolicyVersionInput{
			IdempotencyKey:     "version-1",
			PolicyKey:          policyKey,
			Expression:         firstExpression,
			InputSchemaVersion: policy.ContextSchemaVersion,
			CreatedBy:          "test",
		}
		err := database.WithTx(ctx, pool, func(tx *database.Tx) error {
			var err error
			version1, err = policy.CreatePolicyVersion(ctx, tx, engine, input)
			return err
		})
		if err != nil {
			t.Fatalf("create version 1: %v", err)
		}
		if version1.Version != 1 || version1.Status != "DRAFT" || len(version1.Checksum) != sha256.Size {
			t.Fatalf("version 1 = %+v, want draft checksummed version 1", version1)
		}

		var replay policy.PolicyVersion
		err = database.WithTx(ctx, pool, func(tx *database.Tx) error {
			var err error
			replay, err = policy.CreatePolicyVersion(ctx, tx, engine, input)
			return err
		})
		if err != nil {
			t.Fatalf("replay version 1: %v", err)
		}
		if !replay.Replayed || replay.ID != version1.ID {
			t.Errorf("version 1 replay = %+v, want same version marked replayed", replay)
		}

		// A policy change creates the next version; old versions remain stored.
		version2Input := policy.CreatePolicyVersionInput{
			IdempotencyKey:     "version-2",
			PolicyKey:          policyKey,
			Expression:         secondExpression,
			InputSchemaVersion: policy.ContextSchemaVersion,
			CreatedBy:          "test",
		}
		err = database.WithTx(ctx, pool, func(tx *database.Tx) error {
			var err error
			version2, err = policy.CreatePolicyVersion(ctx, tx, engine, version2Input)
			return err
		})
		if err != nil {
			t.Fatalf("create version 2: %v", err)
		}
		if version2.Version != 2 || version2.Status != "DRAFT" {
			t.Fatalf("version 2 = %+v, want draft version 2", version2)
		}
		assertPolicyCount(t, ctx, pool, "policy versions", 2,
			`SELECT count(*) FROM policy.policy_versions WHERE policy_id = $1::uuid`, version1.PolicyID)
	})

	t.Run("evaluation before activation is rejected", func(t *testing.T) {
		err := database.WithTx(ctx, pool, func(tx *database.Tx) error {
			_, err := policy.EvaluatePolicy(ctx, tx, engine, policy.EvalInput{
				IdempotencyKey:     "eval-before-activation",
				PolicyKey:          policyKey,
				Version:            version1.Version,
				InputSchemaVersion: policy.ContextSchemaVersion,
				Context:            baseEvalContext(),
			})
			return err
		})
		if !errors.Is(err, policy.ErrPolicyVersionNotEvaluable) {
			t.Fatalf("draft evaluation error = %v, want ErrPolicyVersionNotEvaluable", err)
		}
		assertPolicyCount(t, ctx, pool, "eval traces before activation", 0,
			`SELECT count(*) FROM policy.eval_traces WHERE policy_key = $1`, policyKey)
	})

	t.Run("activate signed versions and reject bad snapshots", func(t *testing.T) {
		signedAt := time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)
		badSnapshot := signPolicySnapshot(t, policyKey, version2, privateKey, keyID, signedAt)
		badSnapshot.Signature = append([]byte(nil), badSnapshot.Signature...)
		badSnapshot.Signature[0] ^= 0xff
		err := database.WithTx(ctx, pool, func(tx *database.Tx) error {
			_, err := policy.ActivatePolicyVersion(ctx, tx, policy.ActivatePolicyVersionInput{
				IdempotencyKey: "activate-v2-bad-signature",
				PolicyKey:      policyKey,
				Version:        version2.Version,
				Snapshot:       badSnapshot,
			})
			return err
		})
		if !errors.Is(err, policy.ErrInvalidSignature) {
			t.Fatalf("bad signature error = %v, want ErrInvalidSignature", err)
		}

		version1Snapshot := signPolicySnapshot(t, policyKey, version1, privateKey, keyID, signedAt)
		var activated1 policy.PolicyVersion
		err = database.WithTx(ctx, pool, func(tx *database.Tx) error {
			var err error
			activated1, err = policy.ActivatePolicyVersion(ctx, tx, policy.ActivatePolicyVersionInput{
				IdempotencyKey: "activate-v1",
				PolicyKey:      policyKey,
				Version:        version1.Version,
				Snapshot:       version1Snapshot,
			})
			return err
		})
		if err != nil {
			t.Fatalf("activate version 1: %v", err)
		}
		if activated1.Status != "ACTIVE" || activated1.ActivatedAt == nil ||
			activated1.Snapshot == nil || activated1.Snapshot.ID == "" {
			t.Fatalf("activated version 1 = %+v, want active signed snapshot", activated1)
		}

		version2Snapshot := signPolicySnapshot(t, policyKey, version2, privateKey, keyID, signedAt.Add(time.Hour))
		var activated2 policy.PolicyVersion
		err = database.WithTx(ctx, pool, func(tx *database.Tx) error {
			var err error
			activated2, err = policy.ActivatePolicyVersion(ctx, tx, policy.ActivatePolicyVersionInput{
				IdempotencyKey: "activate-v2",
				PolicyKey:      policyKey,
				Version:        version2.Version,
				Snapshot:       version2Snapshot,
			})
			return err
		})
		if err != nil {
			t.Fatalf("activate version 2: %v", err)
		}
		if activated2.Status != "ACTIVE" {
			t.Fatalf("activated version 2 status = %s, want ACTIVE", activated2.Status)
		}

		var statuses []string
		err = database.WithTx(ctx, pool, func(tx *database.Tx) error {
			got, err := policy.GetPolicy(ctx, tx, policyKey)
			if err != nil {
				return err
			}
			for _, version := range got.Versions {
				statuses = append(statuses, version.Status)
			}
			return nil
		})
		if err != nil {
			t.Fatalf("get policy after activation: %v", err)
		}
		if strings.Join(statuses, ",") != "SUPERSEDED,ACTIVE" {
			t.Errorf("version statuses = %v, want SUPERSEDED,ACTIVE", statuses)
		}
	})

	t.Run("evaluate, trace, replay, old version, conflict", func(t *testing.T) {
		var result1 policy.EvalResult
		err := database.WithTx(ctx, pool, func(tx *database.Tx) error {
			var err error
			result1, err = policy.EvaluatePolicy(ctx, tx, engine, policy.EvalInput{
				IdempotencyKey:     "eval-v1",
				PolicyKey:          policyKey,
				Version:            version1.Version,
				InputSchemaVersion: policy.ContextSchemaVersion,
				Context:            baseEvalContext(),
			})
			return err
		})
		if err != nil {
			t.Fatalf("evaluate version 1: %v", err)
		}
		if !result1.Result || result1.ReasonCode != policy.ReasonCodeApproved {
			t.Errorf("version 1 result = %+v, want approved true", result1)
		}
		if result1.TraceID == "" || result1.Replayed || len(result1.InputDigest) != sha256.Size {
			t.Errorf("version 1 trace metadata = %+v, want trace id and digest", result1)
		}
		if result1.PolicyVersion != policy.PolicyVersionLabel(policyKey, 1) {
			t.Errorf("policy version = %q, want %q", result1.PolicyVersion, policy.PolicyVersionLabel(policyKey, 1))
		}

		var replay policy.EvalResult
		err = database.WithTx(ctx, pool, func(tx *database.Tx) error {
			var err error
			replay, err = policy.EvaluatePolicy(ctx, tx, engine, policy.EvalInput{
				IdempotencyKey:     "eval-v1",
				PolicyKey:          policyKey,
				Version:            version1.Version,
				InputSchemaVersion: policy.ContextSchemaVersion,
				Context:            baseEvalContext(),
			})
			return err
		})
		if err != nil {
			t.Fatalf("replay evaluation: %v", err)
		}
		if !replay.Replayed || replay.TraceID != result1.TraceID || replay.Result != result1.Result {
			t.Errorf("replay result = %+v, want same trace marked replayed", replay)
		}

		var trace struct {
			policyKey     string
			policyVersion int32
			reasonCode    string
			inputDigest   []byte
			inputSummary  []byte
			result        []byte
			snapshotID    string
			durationUS    int64
		}
		err = pool.QueryRow(ctx, `
			SELECT policy_key, policy_version, reason_code, input_digest,
			       input_summary, result, snapshot_id::text, duration_us
			FROM policy.eval_traces
			WHERE id = $1::uuid`, result1.TraceID).Scan(
			&trace.policyKey,
			&trace.policyVersion,
			&trace.reasonCode,
			&trace.inputDigest,
			&trace.inputSummary,
			&trace.result,
			&trace.snapshotID,
			&trace.durationUS,
		)
		if err != nil {
			t.Fatalf("query eval trace: %v", err)
		}
		if trace.policyKey != policyKey || trace.policyVersion != 1 || trace.reasonCode != policy.ReasonCodeApproved {
			t.Errorf("trace identity = %+v, want policy v1 approved", trace)
		}
		if string(trace.inputDigest) != string(result1.InputDigest) || trace.snapshotID == "" || trace.durationUS < 0 {
			t.Errorf("trace digest/snapshot/duration = %+v", trace)
		}
		var summary map[string]any
		if err := json.Unmarshal(trace.inputSummary, &summary); err != nil {
			t.Fatalf("decode trace input summary: %v", err)
		}
		if summary["pool_id"] != "11111111-1111-1111-1111-111111111111" ||
			summary["quota_id"] != "22222222-2222-2222-2222-222222222222" {
			t.Errorf("trace input summary = %v, want pool and quota ids", summary)
		}
		var traceResult struct {
			Result bool `json:"result"`
		}
		if err := json.Unmarshal(trace.result, &traceResult); err != nil {
			t.Fatalf("decode trace result: %v", err)
		}
		if !traceResult.Result {
			t.Error("trace result = false, want true")
		}
		assertPolicyCount(t, ctx, pool, "eval traces after replay", 1,
			`SELECT count(*) FROM policy.eval_traces WHERE policy_key = $1`, policyKey)

		// Active version 2 uses a stricter rule and rejects the same fixed input.
		var result2 policy.EvalResult
		err = database.WithTx(ctx, pool, func(tx *database.Tx) error {
			var err error
			result2, err = policy.EvaluatePolicy(ctx, tx, engine, policy.EvalInput{
				IdempotencyKey:     "eval-v2",
				PolicyKey:          policyKey,
				Version:            version2.Version,
				InputSchemaVersion: policy.ContextSchemaVersion,
				Context:            baseEvalContext(),
			})
			return err
		})
		if err != nil {
			t.Fatalf("evaluate version 2: %v", err)
		}
		if result2.Result || result2.ReasonCode != policy.ReasonCodeRejected {
			t.Errorf("version 2 result = %+v, want rejected false", result2)
		}

		// Superseded version 1 still evaluates with its old expression.
		var oldResult policy.EvalResult
		err = database.WithTx(ctx, pool, func(tx *database.Tx) error {
			var err error
			oldResult, err = policy.EvaluatePolicy(ctx, tx, engine, policy.EvalInput{
				IdempotencyKey:     "eval-v1-after-supersede",
				PolicyKey:          policyKey,
				Version:            version1.Version,
				InputSchemaVersion: policy.ContextSchemaVersion,
				Context:            baseEvalContext(),
			})
			return err
		})
		if err != nil {
			t.Fatalf("evaluate old version after supersede: %v", err)
		}
		if !oldResult.Result || oldResult.ReasonCode != policy.ReasonCodeApproved {
			t.Errorf("old version result = %+v, want approved true", oldResult)
		}
		assertPolicyCount(t, ctx, pool, "eval traces for both versions", 3,
			`SELECT count(*) FROM policy.eval_traces WHERE policy_key = $1`, policyKey)

		changedContext := baseEvalContext()
		changedContext.Quota.PaidAmount.Amount = 100000
		err = database.WithTx(ctx, pool, func(tx *database.Tx) error {
			_, err := policy.EvaluatePolicy(ctx, tx, engine, policy.EvalInput{
				IdempotencyKey:     "eval-v1",
				PolicyKey:          policyKey,
				Version:            version1.Version,
				InputSchemaVersion: policy.ContextSchemaVersion,
				Context:            changedContext,
			})
			return err
		})
		if !errors.Is(err, ledger.ErrIdempotencyConflict) {
			t.Fatalf("conflicting eval input error = %v, want ErrIdempotencyConflict", err)
		}

		err = database.WithTx(ctx, pool, func(tx *database.Tx) error {
			_, err := policy.EvaluatePolicy(ctx, tx, engine, policy.EvalInput{
				IdempotencyKey:     "eval-wrong-schema",
				PolicyKey:          policyKey,
				Version:            version1.Version,
				InputSchemaVersion: "v2",
				Context:            baseEvalContext(),
			})
			return err
		})
		if !errors.Is(err, policy.ErrInvalidInput) {
			t.Fatalf("wrong schema error = %v, want ErrInvalidInput", err)
		}

		err = database.WithTx(ctx, pool, func(tx *database.Tx) error {
			_, err := policy.EvaluatePolicy(ctx, tx, engine, policy.EvalInput{
				IdempotencyKey:     "eval-missing-version",
				PolicyKey:          policyKey,
				Version:            99,
				InputSchemaVersion: policy.ContextSchemaVersion,
				Context:            baseEvalContext(),
			})
			return err
		})
		if !errors.Is(err, policy.ErrPolicyVersionNotFound) {
			t.Fatalf("missing version error = %v, want ErrPolicyVersionNotFound", err)
		}
	})

	t.Run("snapshot and retired key guards", func(t *testing.T) {
		now := time.Date(2030, 2, 1, 0, 0, 0, 0, time.UTC)
		checksumPolicy := "snapshot.checksum"
		createPolicyWithVersion(t, ctx, pool, engine, "policy-checksum", checksumPolicy, `true`)
		var checksumVersion policy.PolicyVersion
		err := database.WithTx(ctx, pool, func(tx *database.Tx) error {
			got, err := policy.GetPolicy(ctx, tx, checksumPolicy)
			if err != nil {
				return err
			}
			checksumVersion = got.Versions[0]
			return nil
		})
		if err != nil {
			t.Fatalf("load checksum policy version: %v", err)
		}
		badChecksum := signPolicySnapshot(t, checksumPolicy, checksumVersion, privateKey, keyID, now)
		badChecksum.PayloadChecksum = append([]byte(nil), badChecksum.PayloadChecksum...)
		badChecksum.PayloadChecksum[0] ^= 0xff
		err = database.WithTx(ctx, pool, func(tx *database.Tx) error {
			_, err := policy.ActivatePolicyVersion(ctx, tx, policy.ActivatePolicyVersionInput{
				IdempotencyKey: "activate-bad-checksum",
				PolicyKey:      checksumPolicy,
				Version:        checksumVersion.Version,
				Snapshot:       badChecksum,
			})
			return err
		})
		if !errors.Is(err, policy.ErrInvalidSnapshot) {
			t.Fatalf("bad checksum error = %v, want ErrInvalidSnapshot", err)
		}

		payloadPolicy := "snapshot.payload"
		createPolicyWithVersion(t, ctx, pool, engine, "policy-payload", payloadPolicy, `true`)
		var payloadVersion policy.PolicyVersion
		err = database.WithTx(ctx, pool, func(tx *database.Tx) error {
			got, err := policy.GetPolicy(ctx, tx, payloadPolicy)
			if err != nil {
				return err
			}
			payloadVersion = got.Versions[0]
			return nil
		})
		if err != nil {
			t.Fatalf("load payload policy version: %v", err)
		}
		mismatchedPayload, err := policy.CanonicalSnapshotPayload(
			payloadPolicy, payloadVersion.Version, `false`,
			payloadVersion.InputSchemaVersion, payloadVersion.Checksum,
		)
		if err != nil {
			t.Fatalf("build mismatched payload: %v", err)
		}
		payloadDigest := sha256.Sum256(mismatchedPayload)
		badPayload := policy.SignedSnapshot{
			Payload:            mismatchedPayload,
			PayloadChecksum:    payloadDigest[:],
			SignatureAlgorithm: "ed25519",
			SigningKeyID:       keyID,
			Signature:          ed25519.Sign(privateKey, mismatchedPayload),
			SignedAt:           now,
		}
		err = database.WithTx(ctx, pool, func(tx *database.Tx) error {
			_, err := policy.ActivatePolicyVersion(ctx, tx, policy.ActivatePolicyVersionInput{
				IdempotencyKey: "activate-bad-payload",
				PolicyKey:      payloadPolicy,
				Version:        payloadVersion.Version,
				Snapshot:       badPayload,
			})
			return err
		})
		if !errors.Is(err, policy.ErrInvalidSnapshot) {
			t.Fatalf("bad payload error = %v, want ErrInvalidSnapshot", err)
		}

		// A retired key cannot sign a new activation.
		retiredPublic, retiredPrivate, err := ed25519.GenerateKey(rand.Reader)
		if err != nil {
			t.Fatalf("generate retired key: %v", err)
		}
		err = database.WithTx(ctx, pool, func(tx *database.Tx) error {
			_, err := policy.RegisterSigningKey(ctx, tx, policy.RegisterSigningKeyInput{
				IdempotencyKey: "signing-key-retired",
				ID:             "retired-key",
				Algorithm:      "ed25519",
				PublicKey:      retiredPublic,
			})
			return err
		})
		if err != nil {
			t.Fatalf("register retired key: %v", err)
		}
		if _, err := pool.Exec(ctx, `
			UPDATE policy.signing_keys SET status = 'RETIRED', retired_at = now()
			WHERE id = 'retired-key'`); err != nil {
			t.Fatalf("retire signing key: %v", err)
		}
		retiredPolicy := "retired.rule"
		createPolicyWithVersion(t, ctx, pool, engine, "policy-retired-key", retiredPolicy, `true`)
		var retiredVersion policy.PolicyVersion
		err = database.WithTx(ctx, pool, func(tx *database.Tx) error {
			got, err := policy.GetPolicy(ctx, tx, retiredPolicy)
			if err != nil {
				return err
			}
			retiredVersion = got.Versions[0]
			return nil
		})
		if err != nil {
			t.Fatalf("load retired policy version: %v", err)
		}
		retiredSnapshot := signPolicySnapshot(t, retiredPolicy, retiredVersion, retiredPrivate, "retired-key", now)
		err = database.WithTx(ctx, pool, func(tx *database.Tx) error {
			_, err := policy.ActivatePolicyVersion(ctx, tx, policy.ActivatePolicyVersionInput{
				IdempotencyKey: "activate-with-retired-key",
				PolicyKey:      retiredPolicy,
				Version:        retiredVersion.Version,
				Snapshot:       retiredSnapshot,
			})
			return err
		})
		if !errors.Is(err, policy.ErrSigningKeyNotActive) {
			t.Fatalf("retired key error = %v, want ErrSigningKeyNotActive", err)
		}
	})
}

func createPolicyWithVersion(t *testing.T, ctx context.Context, pool *pgxpool.Pool, engine *policy.Engine, prefix, policyKey, expression string) {
	t.Helper()
	err := database.WithTx(ctx, pool, func(tx *database.Tx) error {
		if _, err := policy.CreatePolicy(ctx, tx, policy.CreatePolicyInput{
			IdempotencyKey: prefix + "-policy",
			PolicyKey:      policyKey,
			Name:           "Test policy " + policyKey,
		}); err != nil {
			return err
		}
		_, err := policy.CreatePolicyVersion(ctx, tx, engine, policy.CreatePolicyVersionInput{
			IdempotencyKey:     prefix + "-version",
			PolicyKey:          policyKey,
			Expression:         expression,
			InputSchemaVersion: policy.ContextSchemaVersion,
		})
		return err
	})
	if err != nil {
		t.Fatalf("create policy %s: %v", policyKey, err)
	}
}

func signPolicySnapshot(
	t *testing.T,
	policyKey string,
	version policy.PolicyVersion,
	privateKey ed25519.PrivateKey,
	keyID string,
	signedAt time.Time,
) policy.SignedSnapshot {
	t.Helper()
	payload, err := policy.CanonicalSnapshotPayload(
		policyKey,
		version.Version,
		version.Expression,
		version.InputSchemaVersion,
		version.Checksum,
	)
	if err != nil {
		t.Fatalf("canonical snapshot payload: %v", err)
	}
	checksum := sha256.Sum256(payload)
	return policy.SignedSnapshot{
		Payload:            payload,
		PayloadChecksum:    checksum[:],
		SignatureAlgorithm: "ed25519",
		SigningKeyID:       keyID,
		Signature:          ed25519.Sign(privateKey, payload),
		SignedAt:           signedAt,
	}
}

func openPolicyTestPool(t *testing.T) (*pgxpool.Pool, *pgxpool.Pool) {
	t.Helper()

	dsn := os.Getenv("TRANCHE_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skipf("TRANCHE_TEST_DATABASE_URL is not set; skipping PostgreSQL integration tests")
	}
	ctx := context.Background()

	adminPool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatalf("create admin pool: %v", err)
	}
	t.Cleanup(adminPool.Close)
	if err := adminPool.Ping(ctx); err != nil {
		t.Fatalf("ping admin pool: %v", err)
	}

	dbName := fmt.Sprintf("tranche_policy_test_%d", time.Now().UnixNano())
	quotedDB := pgx.Identifier{dbName}.Sanitize()
	if _, err := adminPool.Exec(ctx, "CREATE DATABASE "+quotedDB); err != nil {
		t.Fatalf("create test database: %v", err)
	}
	t.Cleanup(func() {
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if _, err := adminPool.Exec(cleanupCtx, `
			SELECT pg_terminate_backend(pid)
			FROM pg_stat_activity
			WHERE datname = $1 AND pid <> pg_backend_pid()`, dbName); err != nil {
			t.Errorf("terminate test database connections: %v", err)
			return
		}
		if _, err := adminPool.Exec(cleanupCtx, "DROP DATABASE IF EXISTS "+quotedDB); err != nil {
			t.Errorf("drop test database: %v", err)
		}
	})

	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatalf("parse test database URL: %v", err)
	}
	cfg.ConnConfig.Database = dbName
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatalf("create test pool: %v", err)
	}
	t.Cleanup(pool.Close)
	if err := pool.Ping(ctx); err != nil {
		t.Fatalf("ping test database: %v", err)
	}
	if _, err := database.Migrate(ctx, pool); err != nil {
		t.Fatalf("run migrations: %v", err)
	}
	return pool, adminPool
}

func assertPolicyCount(t *testing.T, ctx context.Context, pool *pgxpool.Pool, label string, want int, query string, args ...any) {
	t.Helper()
	var got int
	if err := pool.QueryRow(ctx, query, args...).Scan(&got); err != nil {
		t.Fatalf("query %s count: %v", label, err)
	}
	if got != want {
		t.Errorf("%s count = %d, want %d", label, got, want)
	}
}
