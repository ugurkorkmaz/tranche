package testutil

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ugurkorkmaz/tranche/internal/database"
	"github.com/ugurkorkmaz/tranche/internal/policy"
)

// PolicyFixture describes one test policy and its bindings.
type PolicyFixture struct {
	PolicyKey    string
	SigningKeyID string
	Name         string
	Expression   string
	PoolID       string
	Operations   []string
	RegisterKey  string
	CreateKey    string
	VersionKey   string
	ActivateKey  string
	BindKey      func(operation string) string
	BoundBy      string
}

// BindPolicy registers a signing key, creates and activates a policy version,
// then binds it to cfg.PoolID for each operation.
func BindPolicy(t *testing.T, ctx context.Context, db *pgxpool.Pool, engine *policy.Engine, cfg PolicyFixture) policy.PolicyVersion {
	t.Helper()
	publicKey, privateKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("generate signing key: %v", err)
	}
	var version policy.PolicyVersion
	err = database.WithTx(ctx, db, func(tx *database.Tx) error {
		if _, err := policy.RegisterSigningKey(ctx, tx, policy.RegisterSigningKeyInput{
			IdempotencyKey: cfg.RegisterKey,
			ID:             cfg.SigningKeyID,
			Algorithm:      "ed25519",
			PublicKey:      publicKey,
		}); err != nil {
			return err
		}
		if _, err := policy.CreatePolicy(ctx, tx, policy.CreatePolicyInput{
			IdempotencyKey: cfg.CreateKey,
			PolicyKey:      cfg.PolicyKey,
			Name:           cfg.Name,
		}); err != nil {
			return err
		}
		var err error
		version, err = policy.CreatePolicyVersion(ctx, tx, engine, policy.CreatePolicyVersionInput{
			IdempotencyKey:     cfg.VersionKey,
			PolicyKey:          cfg.PolicyKey,
			Version:            1,
			Expression:         cfg.Expression,
			InputSchemaVersion: policy.ContextSchemaVersionV2,
		})
		if err != nil {
			return err
		}
		payload, err := policy.CanonicalSnapshotPayload(
			cfg.PolicyKey, version.Version, version.Expression,
			version.InputSchemaVersion, version.Checksum,
		)
		if err != nil {
			return err
		}
		digest := sha256.Sum256(payload)
		if _, err := policy.ActivatePolicyVersion(ctx, tx, policy.ActivatePolicyVersionInput{
			IdempotencyKey: cfg.ActivateKey,
			PolicyKey:      cfg.PolicyKey,
			Version:        version.Version,
			Snapshot: policy.SignedSnapshot{
				Payload:            payload,
				PayloadChecksum:    digest[:],
				SignatureAlgorithm: "ed25519",
				SigningKeyID:       cfg.SigningKeyID,
				Signature:          ed25519.Sign(privateKey, payload),
				SignedAt:           time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC),
			},
		}); err != nil {
			return err
		}
		for _, operation := range cfg.Operations {
			if _, err := policy.SetPolicyBinding(ctx, tx, policy.SetPolicyBindingInput{
				IdempotencyKey:  cfg.BindKey(operation),
				PoolID:          cfg.PoolID,
				Operation:       operation,
				PolicyVersionID: version.ID,
				BoundBy:         cfg.BoundBy,
			}); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("bind test policy %s: %v", cfg.PolicyKey, err)
	}
	return version
}
