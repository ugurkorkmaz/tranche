package api_test

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/protobuf/types/known/timestamppb"

	policyv1 "github.com/ugurkorkmaz/tranche/internal/contracts/policy/v1"
	"github.com/ugurkorkmaz/tranche/internal/policy"
)

const allowBoundOperationsExpression = `actor.subject != "" && (mutation.operation == "ALLOCATION" || mutation.operation == "REVISION" || mutation.operation == "TRANSFER")`

func bindTestPoolPolicy(t *testing.T, ctx context.Context, conn *grpc.ClientConn, poolID string, operations ...string) string {
	t.Helper()
	client := policyv1.NewPolicyServiceClient(conn)
	policyKey := "test.binding." + poolID
	signingKeyID := "test-key-" + poolID
	publicKey, privateKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("generate signing key: %v", err)
	}
	if _, err := client.RegisterSigningKey(ctx, &policyv1.RegisterSigningKeyRequest{
		IdempotencyKey: "test-bind-key-" + poolID,
		Id:             signingKeyID,
		Algorithm:      "ed25519",
		PublicKey:      publicKey,
	}); err != nil {
		t.Fatalf("register fixture signing key: %v", err)
	}
	if _, err := client.CreatePolicy(ctx, &policyv1.CreatePolicyRequest{
		IdempotencyKey: "test-bind-policy-" + poolID,
		PolicyKey:      policyKey,
		Name:           "Test bound policy " + poolID,
	}); err != nil {
		t.Fatalf("create fixture policy: %v", err)
	}
	createdVersion, err := client.CreatePolicyVersion(ctx, &policyv1.CreatePolicyVersionRequest{
		PolicyKey:          policyKey,
		IdempotencyKey:     "test-bind-version-" + poolID,
		Version:            1,
		Expression:         allowBoundOperationsExpression,
		InputSchemaVersion: policy.ContextSchemaVersionV2,
	})
	if err != nil {
		t.Fatalf("create fixture policy version: %v", err)
	}
	version := createdVersion.PolicyVersion
	payload, err := policy.CanonicalSnapshotPayload(
		policyKey, version.Version, version.Expression,
		version.InputSchemaVersion, version.Checksum,
	)
	if err != nil {
		t.Fatalf("canonical fixture snapshot payload: %v", err)
	}
	digest := sha256.Sum256(payload)
	if _, err := client.ActivatePolicyVersion(ctx, &policyv1.ActivatePolicyVersionRequest{
		PolicyKey:      policyKey,
		Version:        version.Version,
		IdempotencyKey: "test-bind-activate-" + poolID,
		Snapshot: &policyv1.SignedPolicySnapshot{
			Payload:            payload,
			PayloadChecksum:    digest[:],
			SignatureAlgorithm: "ed25519",
			SigningKeyId:       signingKeyID,
			Signature:          ed25519.Sign(privateKey, payload),
			SignedAt:           timestamppb.New(time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)),
		},
	}); err != nil {
		t.Fatalf("activate fixture policy version: %v", err)
	}
	for _, operation := range operations {
		if _, err := client.SetPolicyBinding(ctx, &policyv1.SetPolicyBindingRequest{
			IdempotencyKey:  "test-bind-set-" + poolID + "-" + operation,
			PoolId:          poolID,
			Operation:       testPolicyOperation(operation),
			PolicyVersionId: version.Id,
		}); err != nil {
			t.Fatalf("set fixture binding %s: %v", operation, err)
		}
	}
	return policy.PolicyVersionLabel(policyKey, version.Version)
}

func testPolicyOperation(operation string) policyv1.PolicyOperation {
	switch operation {
	case policy.OperationAllocation:
		return policyv1.PolicyOperation_POLICY_OPERATION_ALLOCATION
	case policy.OperationRevision:
		return policyv1.PolicyOperation_POLICY_OPERATION_REVISION
	case policy.OperationTransfer:
		return policyv1.PolicyOperation_POLICY_OPERATION_TRANSFER
	default:
		return policyv1.PolicyOperation_POLICY_OPERATION_UNSPECIFIED
	}
}
