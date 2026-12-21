package policy_test

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"testing"
	"time"

	"github.com/ugurkorkmaz/tranche/internal/database"
	"github.com/ugurkorkmaz/tranche/internal/policy"
)

func TestVerifySnapshots(t *testing.T) {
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
		keyID      = "verify-key-1"
		policyKey  = "verify.policy"
		expression = `true`
	)
	if err := database.WithTx(ctx, pool, func(tx *database.Tx) error {
		_, err := policy.RegisterSigningKey(ctx, tx, policy.RegisterSigningKeyInput{
			IdempotencyKey: "verify-signing-key",
			ID:             keyID,
			Algorithm:      "ed25519",
			PublicKey:      publicKey,
		})
		return err
	}); err != nil {
		t.Fatalf("register signing key: %v", err)
	}
	createPolicyWithVersion(t, ctx, pool, engine, "verify", policyKey, expression)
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
			IdempotencyKey: "verify-activate",
			PolicyKey:      policyKey,
			Version:        version.Version,
			Snapshot:       snapshot,
		})
		return err
	}); err != nil {
		t.Fatalf("activate policy version: %v", err)
	}

	verify := func() (policy.SnapshotVerificationReport, error) {
		t.Helper()
		var report policy.SnapshotVerificationReport
		err := database.WithTx(ctx, pool, func(tx *database.Tx) error {
			var err error
			report, err = policy.VerifySnapshots(ctx, tx)
			return err
		})
		return report, err
	}

	// Retiring a key must not invalidate historical snapshots it signed.
	if err := database.WithTx(ctx, pool, func(tx *database.Tx) error {
		policyTx, err := tx.Scoped(database.Policy)
		if err != nil {
			return err
		}
		_, err = policyTx.Exec(ctx, `
			UPDATE signing_keys SET status = 'RETIRED', retired_at = now()
			WHERE id = $1`, keyID)
		return err
	}); err != nil {
		t.Fatalf("retire signing key: %v", err)
	}
	validReport, err := verify()
	if err != nil {
		t.Fatalf("verify valid snapshots: %v", err)
	}
	if validReport.Checked != 1 || validReport.Failed != 0 ||
		len(validReport.Snapshots) != 1 || !validReport.Snapshots[0].Valid ||
		validReport.Snapshots[0].SigningKeyStatus != "RETIRED" {
		t.Fatalf("valid snapshot report = %+v", validReport)
	}

	// Insert a tampered snapshot row for a fresh draft version to prove the
	// verifier reports failures instead of silently accepting bad signatures.
	createPolicyWithVersion(t, ctx, pool, engine, "verify-bad", "verify.bad", `true`)
	var badVersion policy.PolicyVersion
	if err := database.WithTx(ctx, pool, func(tx *database.Tx) error {
		result, err := policy.GetPolicy(ctx, tx, "verify.bad")
		if err != nil {
			return err
		}
		badVersion = result.Versions[0]
		return nil
	}); err != nil {
		t.Fatalf("get bad policy: %v", err)
	}
	if err := database.WithTx(ctx, pool, func(tx *database.Tx) error {
		policyTx, err := tx.Scoped(database.Policy)
		if err != nil {
			return err
		}
		_, err = policyTx.Exec(ctx, `
			INSERT INTO policy_snapshots (
				policy_version_id, payload, payload_checksum, signature_algorithm,
				signing_key_id, signature, signed_at
			)
			VALUES ($1::uuid, $2, $3, 'ed25519', $4, $5, now())`,
			badVersion.ID, []byte(`{"tampered":true}`), []byte{1, 2, 3},
			keyID, make([]byte, ed25519.SignatureSize))
		return err
	}); err != nil {
		t.Fatalf("insert tampered snapshot: %v", err)
	}
	badReport, err := verify()
	if !errors.Is(err, policy.ErrSnapshotVerificationFailed) {
		t.Fatalf("tampered snapshot error = %v, want ErrSnapshotVerificationFailed", err)
	}
	if badReport.Checked != 2 || badReport.Failed != 1 {
		t.Fatalf("tampered snapshot report = %+v", badReport)
	}
	invalidCount := 0
	for _, item := range badReport.Snapshots {
		if !item.Valid && item.Error != "" {
			invalidCount++
		}
	}
	if invalidCount != 1 {
		t.Errorf("invalid snapshot entries = %d, want 1", invalidCount)
	}
	if _, err := policy.VerifySnapshots(ctx, nil); !errors.Is(err, policy.ErrInvalidInput) {
		t.Fatalf("nil tx error = %v, want ErrInvalidInput", err)
	}
}
