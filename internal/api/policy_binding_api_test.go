package api_test

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/ugurkorkmaz/tranche/internal/api"
	commonv1 "github.com/ugurkorkmaz/tranche/internal/contracts/common/v1"
	policyv1 "github.com/ugurkorkmaz/tranche/internal/contracts/policy/v1"
	poolv1 "github.com/ugurkorkmaz/tranche/internal/contracts/pool/v1"
	"github.com/ugurkorkmaz/tranche/internal/policy"
)

func TestPolicyBindingAPI(t *testing.T) {
	db, _ := openAPITestPool(t)
	server, conn := startCoreAPIServer(t, db, api.Config{
		AuthMode:      api.AuthModeJWT,
		JWTIssuer:     testJWTIssuer,
		JWTAudience:   testJWTAudience,
		JWTHMACSecret: testJWTSecret,
	})
	now := time.Now().Unix()
	tokenFor := func(subject, role string) string {
		return signHS256Token(t, testJWTSecret, "HS256", map[string]any{
			"sub": subject, "iss": testJWTIssuer, "aud": testJWTAudience,
			"exp": now + 3600, "role": role,
		})
	}
	withToken := func(token string) context.Context {
		return metadata.AppendToOutgoingContext(context.Background(),
			"authorization", "Bearer "+token,
		)
	}
	ctxAdmin := withToken(tokenFor("admin-1", "admin"))
	ctxOperator := withToken(tokenFor("ops-1", "operator"))
	ctxMember := metadata.AppendToOutgoingContext(context.Background(),
		"authorization", "Bearer "+signHS256Token(t, testJWTSecret, "HS256", map[string]any{
			"sub": "member-1", "participant_id": "11111111-1111-1111-1111-111111111111",
			"iss": testJWTIssuer, "aud": testJWTAudience,
			"exp": now + 3600, "role": "member",
		}),
	)

	t.Run("role map", func(t *testing.T) {
		admin := api.Identity{Subject: "a", Roles: []api.Role{api.RoleAdmin}}
		operator := api.Identity{Subject: "o", Roles: []api.Role{api.RoleOperator}}
		member := api.Identity{Subject: "m", Roles: []api.Role{api.RoleMember}}
		set := "/tranche.policy.v1.PolicyService/SetPolicyBinding"
		get := "/tranche.policy.v1.PolicyService/GetPolicyBinding"
		list := "/tranche.policy.v1.PolicyService/ListPolicyBindings"
		if err := api.AuthorizeMethod(admin, set, false); err != nil {
			t.Errorf("admin SetPolicyBinding error = %v", err)
		}
		if err := api.AuthorizeMethod(operator, set, false); err == nil {
			t.Error("operator SetPolicyBinding allowed, want permission denied")
		}
		if err := api.AuthorizeMethod(operator, get, false); err != nil {
			t.Errorf("operator GetPolicyBinding error = %v", err)
		}
		if err := api.AuthorizeMethod(operator, list, false); err != nil {
			t.Errorf("operator ListPolicyBindings error = %v", err)
		}
		if err := api.AuthorizeMethod(member, get, false); err == nil {
			t.Error("member GetPolicyBinding allowed, want permission denied")
		}
		if _, ok := api.RequiredRoleForMethod(set); !ok {
			t.Error("SetPolicyBinding has no role permission")
		}
	})

	policyClient := policyv1.NewPolicyServiceClient(conn)
	poolClient := poolv1.NewPoolServiceClient(conn)

	publicKey, privateKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("generate signing key: %v", err)
	}
	if _, err := policyClient.RegisterSigningKey(ctxAdmin, &policyv1.RegisterSigningKeyRequest{
		IdempotencyKey: "binding-api-key",
		Id:             "binding-api-key",
		Algorithm:      "ed25519",
		PublicKey:      publicKey,
	}); err != nil {
		t.Fatalf("register signing key: %v", err)
	}
	const policyKey = "binding.api.policy"
	if _, err := policyClient.CreatePolicy(ctxAdmin, &policyv1.CreatePolicyRequest{
		IdempotencyKey: "binding-api-policy",
		PolicyKey:      policyKey,
		Name:           "Binding API policy",
	}); err != nil {
		t.Fatalf("create policy: %v", err)
	}
	const expression = `quota.state == "ACTIVE"`
	createdVersion, err := policyClient.CreatePolicyVersion(ctxAdmin, &policyv1.CreatePolicyVersionRequest{
		PolicyKey:          policyKey,
		IdempotencyKey:     "binding-api-version",
		Version:            1,
		Expression:         expression,
		InputSchemaVersion: policy.ContextSchemaVersionV2,
	})
	if err != nil {
		t.Fatalf("create policy version: %v", err)
	}
	version := createdVersion.PolicyVersion
	payload, err := policy.CanonicalSnapshotPayload(
		policyKey, version.Version, expression, policy.ContextSchemaVersionV2, version.Checksum,
	)
	if err != nil {
		t.Fatalf("canonical snapshot payload: %v", err)
	}
	digest := sha256.Sum256(payload)
	if _, err := policyClient.ActivatePolicyVersion(ctxAdmin, &policyv1.ActivatePolicyVersionRequest{
		PolicyKey:      policyKey,
		Version:        version.Version,
		IdempotencyKey: "binding-api-activate",
		Snapshot: &policyv1.SignedPolicySnapshot{
			Payload:            payload,
			PayloadChecksum:    digest[:],
			SignatureAlgorithm: "ed25519",
			SigningKeyId:       "binding-api-key",
			Signature:          ed25519.Sign(privateKey, payload),
			SignedAt:           timestamppb.New(time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)),
		},
	}); err != nil {
		t.Fatalf("activate policy version: %v", err)
	}

	createdPool, err := poolClient.CreatePool(ctxOperator, &poolv1.CreatePoolRequest{
		IdempotencyKey:   "binding-api-pool",
		Code:             "BINDING-API",
		Name:             "Binding API Pool",
		Currency:         &commonv1.CurrencySpec{Currency: "TRY", Scale: 2},
		DeliveryStrategy: poolv1.DeliveryStrategy_DELIVERY_STRATEGY_SEQUENTIAL,
		PolicyVersion:    "compat-v1",
	})
	if err != nil {
		t.Fatalf("create pool: %v", err)
	}
	poolID := createdPool.Pool.Id

	if _, err := policyClient.GetPolicyBinding(ctxOperator, &policyv1.GetPolicyBindingRequest{
		PoolId:    poolID,
		Operation: policyv1.PolicyOperation_POLICY_OPERATION_ALLOCATION,
	}); err == nil {
		t.Fatal("missing binding GetPolicyBinding succeeded")
	} else {
		requireGRPCDetail(t, err, codes.NotFound, "NOT_FOUND")
	}
	if _, err := policyClient.SetPolicyBinding(ctxAdmin, &policyv1.SetPolicyBindingRequest{
		IdempotencyKey:  "binding-api-invalid-op",
		PoolId:          poolID,
		Operation:       policyv1.PolicyOperation_POLICY_OPERATION_UNSPECIFIED,
		PolicyVersionId: version.Id,
	}); err == nil {
		t.Fatal("invalid operation SetPolicyBinding succeeded")
	} else {
		requireGRPCDetail(t, err, codes.InvalidArgument, "INVALID_ARGUMENT")
	}
	draftVersion, err := policyClient.CreatePolicyVersion(ctxAdmin, &policyv1.CreatePolicyVersionRequest{
		PolicyKey:          policyKey,
		IdempotencyKey:     "binding-api-draft-version",
		Version:            2,
		Expression:         `true`,
		InputSchemaVersion: policy.ContextSchemaVersionV2,
	})
	if err != nil {
		t.Fatalf("create draft policy version: %v", err)
	}
	if _, err := policyClient.SetPolicyBinding(ctxAdmin, &policyv1.SetPolicyBindingRequest{
		IdempotencyKey:  "binding-api-draft",
		PoolId:          poolID,
		Operation:       policyv1.PolicyOperation_POLICY_OPERATION_REVISION,
		PolicyVersionId: draftVersion.PolicyVersion.Id,
	}); err == nil {
		t.Fatal("draft version SetPolicyBinding succeeded")
	} else {
		requireGRPCDetail(t, err, codes.FailedPrecondition, "FAILED_PRECONDITION")
	}

	setReq := &policyv1.SetPolicyBindingRequest{
		IdempotencyKey:  "binding-api-set",
		PoolId:          poolID,
		Operation:       policyv1.PolicyOperation_POLICY_OPERATION_ALLOCATION,
		PolicyVersionId: version.Id,
	}
	if _, err := policyClient.SetPolicyBinding(ctxOperator, setReq); err == nil {
		t.Fatal("operator SetPolicyBinding succeeded, want permission denied")
	} else {
		requireGRPCDetail(t, err, codes.PermissionDenied, "PERMISSION_DENIED")
	}

	created, err := policyClient.SetPolicyBinding(ctxAdmin, setReq)
	if err != nil {
		t.Fatalf("admin set binding: %v", err)
	}
	binding := created.PolicyBinding
	if binding == nil || binding.PoolId != poolID ||
		binding.Operation != policyv1.PolicyOperation_POLICY_OPERATION_ALLOCATION ||
		binding.PolicyVersionId != version.Id || binding.BoundBy != "admin-1" ||
		binding.CreatedAt == nil || binding.UpdatedAt == nil {
		t.Fatalf("created binding = %+v", binding)
	}
	replay, err := policyClient.SetPolicyBinding(ctxAdmin, setReq)
	if err != nil {
		t.Fatalf("replay set binding: %v", err)
	}
	if replay.PolicyBinding == nil || replay.PolicyBinding.PolicyVersionId != version.Id {
		t.Errorf("replay binding = %+v", replay.PolicyBinding)
	}

	got, err := policyClient.GetPolicyBinding(ctxOperator, &policyv1.GetPolicyBindingRequest{
		PoolId:    poolID,
		Operation: policyv1.PolicyOperation_POLICY_OPERATION_ALLOCATION,
	})
	if err != nil {
		t.Fatalf("operator get binding: %v", err)
	}
	if got.PolicyBinding == nil || got.PolicyBinding.PolicyVersionId != version.Id ||
		got.PolicyBinding.BoundBy != "admin-1" {
		t.Errorf("got binding = %+v", got.PolicyBinding)
	}
	if _, err := policyClient.GetPolicyBinding(ctxMember, &policyv1.GetPolicyBindingRequest{
		PoolId:    poolID,
		Operation: policyv1.PolicyOperation_POLICY_OPERATION_ALLOCATION,
	}); err == nil {
		t.Fatal("member GetPolicyBinding succeeded, want permission denied")
	}

	listed, err := policyClient.ListPolicyBindings(ctxOperator, &policyv1.ListPolicyBindingsRequest{
		PoolId:    poolID,
		Operation: policyv1.PolicyOperation_POLICY_OPERATION_ALLOCATION,
	})
	if err != nil {
		t.Fatalf("operator list bindings: %v", err)
	}
	if len(listed.PolicyBindings) != 1 ||
		listed.PolicyBindings[0].PolicyVersionId != version.Id {
		t.Errorf("listed bindings = %+v", listed.PolicyBindings)
	}

	req, err := http.NewRequestWithContext(ctxAdmin, http.MethodGet,
		"http://"+server.HTTPAddr()+"/v1/policy-bindings/"+poolID+"/"+policyv1.PolicyOperation_POLICY_OPERATION_ALLOCATION.String(),
		nil)
	if err != nil {
		t.Fatalf("build REST get binding request: %v", err)
	}
	req.Header.Set("Authorization", "Bearer "+tokenFor("admin-1", "admin"))
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("REST get binding: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("REST get binding status = %d", resp.StatusCode)
	}
	var rest struct {
		PolicyBinding struct {
			PoolID          string `json:"pool_id"`
			PolicyVersionID string `json:"policy_version_id"`
			BoundBy         string `json:"bound_by"`
		} `json:"policy_binding"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&rest); err != nil {
		t.Fatalf("decode REST binding: %v", err)
	}
	if rest.PolicyBinding.PoolID != poolID || rest.PolicyBinding.PolicyVersionID != version.Id ||
		rest.PolicyBinding.BoundBy != "admin-1" {
		t.Errorf("REST binding = %+v", rest.PolicyBinding)
	}

	t.Run("unbound pool allocation fails closed with 4xx", func(t *testing.T) {
		unboundPool, err := poolClient.CreatePool(ctxOperator, &poolv1.CreatePoolRequest{
			IdempotencyKey:   "binding-api-unbound-pool",
			Code:             "BINDING-UNBOUND",
			Name:             "Unbound Binding Pool",
			Currency:         &commonv1.CurrencySpec{Currency: "TRY", Scale: 2},
			DeliveryStrategy: poolv1.DeliveryStrategy_DELIVERY_STRATEGY_SEQUENTIAL,
			PolicyVersion:    "compat-v1",
			StartsOn:         "2030-01-31",
		})
		if err != nil {
			t.Fatalf("create unbound pool: %v", err)
		}
		if _, err := poolClient.ActivatePool(ctxOperator, &poolv1.ActivatePoolRequest{
			PoolId: unboundPool.Pool.Id, IdempotencyKey: "binding-api-unbound-activate",
		}); err != nil {
			t.Fatalf("activate unbound pool: %v", err)
		}
		unboundQuota, err := poolClient.CreateQuota(ctxOperator, &poolv1.CreateQuotaRequest{
			PoolId: unboundPool.Pool.Id, IdempotencyKey: "binding-api-unbound-quota",
			QuotaNo: "UNBOUND-Q1", ParticipantId: "11111111-1111-1111-1111-111111111111",
			TargetAmount:      &commonv1.Money{Currency: "TRY", Scale: 2, Amount: 12000},
			InstallmentAmount: &commonv1.Money{Currency: "TRY", Scale: 2, Amount: 1000},
			InstallmentCount:  12, TargetPeriod: 2,
			DeliveryStrategy: poolv1.DeliveryStrategy_DELIVERY_STRATEGY_SEQUENTIAL,
			PolicyVersion:    "compat-v1",
		})
		if err != nil {
			t.Fatalf("create unbound quota: %v", err)
		}
		if _, err := poolClient.TransitionQuotaState(ctxOperator, &poolv1.TransitionQuotaStateRequest{
			QuotaId: unboundQuota.Quota.Id, IdempotencyKey: "binding-api-unbound-active",
			TargetState: poolv1.QuotaState_QUOTA_STATE_ACTIVE,
		}); err != nil {
			t.Fatalf("activate unbound quota: %v", err)
		}
		_, err = poolClient.CreateAllocation(ctxOperator, &poolv1.CreateAllocationRequest{
			IdempotencyKey: "binding-api-unbound-allocation",
			Plan: &poolv1.AllocationPlan{
				QuotaId: unboundQuota.Quota.Id, Period: 2,
				Amount:     &commonv1.Money{Currency: "TRY", Scale: 2, Amount: 1000},
				FundingMix: &poolv1.FundingMix{Hold: &commonv1.Money{Currency: "TRY", Scale: 2, Amount: 1000}},
			},
		})
		requireGRPCDetail(t, err, codes.NotFound, "NOT_FOUND")
	})
}
