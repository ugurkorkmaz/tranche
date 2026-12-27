package api_test

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"io"
	"net/http"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/ugurkorkmaz/tranche/internal/api"
	commonv1 "github.com/ugurkorkmaz/tranche/internal/contracts/common/v1"
	policyv1 "github.com/ugurkorkmaz/tranche/internal/contracts/policy/v1"
	runtimev1 "github.com/ugurkorkmaz/tranche/internal/contracts/runtime/v1"
	"github.com/ugurkorkmaz/tranche/internal/database"
	"github.com/ugurkorkmaz/tranche/internal/policy"
	runtimepkg "github.com/ugurkorkmaz/tranche/internal/runtime"
)

func TestAuditLogAndEvalTraceListAPI(t *testing.T) {
	db, _ := openAPITestPool(t)
	server, conn := startCoreAPIServer(t, db, api.Config{})
	ctx := context.Background()

	const entityID = "11111111-1111-1111-1111-111111111111"
	seeds := []runtimepkg.AuditLogInput{
		{
			ActorRef:      "ops-1",
			Action:        "POOL_ACTIVATED",
			EntityType:    "pool",
			EntityID:      entityID,
			PolicyVersion: "v1",
			ReasonCode:    "TEST_REASON",
			Metadata:      json.RawMessage(`{"step":1}`),
		},
		{
			ActorRef:   "ops-2",
			Action:     "QUOTA_VIEWED",
			EntityType: "quota",
		},
	}
	for i, input := range seeds {
		if err := database.WithTx(ctx, db, func(tx *database.Tx) error {
			_, err := runtimepkg.WriteAuditLogInCommand(ctx, tx, input)
			return err
		}); err != nil {
			t.Fatalf("seed audit %d: %v", i, err)
		}
	}

	runtimeClient := runtimev1.NewRuntimeServiceClient(conn)
	t.Run("audit logs through gRPC and REST", func(t *testing.T) {
		all, err := runtimeClient.ListAuditLogs(ctx, &runtimev1.ListAuditLogsRequest{})
		if err != nil {
			t.Fatalf("list audit logs: %v", err)
		}
		if len(all.AuditLogs) != 2 {
			t.Fatalf("audit logs len = %d, want 2", len(all.AuditLogs))
		}
		if all.AuditLogs[0].Action != "QUOTA_VIEWED" || all.AuditLogs[0].Metadata != "{}" {
			t.Errorf("newest audit log = %+v", all.AuditLogs[0])
		}
		filtered, err := runtimeClient.ListAuditLogs(ctx, &runtimev1.ListAuditLogsRequest{
			ActorRef: "ops-1", Action: "POOL_ACTIVATED", EntityType: "pool", EntityId: entityID,
		})
		if err != nil {
			t.Fatalf("filtered audit logs: %v", err)
		}
		if len(filtered.AuditLogs) != 1 {
			t.Fatalf("filtered audit logs len = %d, want 1", len(filtered.AuditLogs))
		}
		item := filtered.AuditLogs[0]
		if item.Id <= 0 || item.ActorRef != "ops-1" || item.EntityId != entityID ||
			item.PolicyVersion != "v1" || item.ReasonCode != "TEST_REASON" ||
			item.Metadata != `{"step": 1}` || item.CreatedAt == nil {
			t.Errorf("filtered audit log = %+v", item)
		}
		_, err = runtimeClient.ListAuditLogs(ctx, &runtimev1.ListAuditLogsRequest{EntityId: "bad"})
		requireGRPCDetail(t, err, codes.InvalidArgument, "INVALID_ARGUMENT")

		resp, err := http.Get("http://" + server.HTTPAddr() + "/v1/audit-logs?action=POOL_ACTIVATED")
		if err != nil {
			t.Fatalf("REST list audit logs: %v", err)
		}
		body, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("REST audit logs status = %d: %s", resp.StatusCode, body)
		}
		var rest struct {
			AuditLogs []struct {
				ID     string `json:"id"`
				Action string `json:"action"`
			} `json:"audit_logs"`
		}
		if err := json.Unmarshal(body, &rest); err != nil {
			t.Fatalf("decode REST audit logs: %v (%s)", err, body)
		}
		if len(rest.AuditLogs) != 1 || rest.AuditLogs[0].Action != "POOL_ACTIVATED" || rest.AuditLogs[0].ID == "" {
			t.Fatalf("REST audit logs = %+v", rest.AuditLogs)
		}
	})

	t.Run("policy evaluation traces through gRPC and REST", func(t *testing.T) {
		client := policyv1.NewPolicyServiceClient(conn)
		publicKey, privateKey, err := ed25519.GenerateKey(rand.Reader)
		if err != nil {
			t.Fatalf("generate key: %v", err)
		}
		if _, err := client.RegisterSigningKey(ctx, &policyv1.RegisterSigningKeyRequest{
			IdempotencyKey: "trace-api-key-1",
			Id:             "trace-api-key",
			Algorithm:      "ed25519",
			PublicKey:      publicKey,
		}); err != nil {
			t.Fatalf("register signing key: %v", err)
		}
		const policyKey = "trace.api.policy"
		if _, err := client.CreatePolicy(ctx, &policyv1.CreatePolicyRequest{
			IdempotencyKey: "trace-api-policy-1",
			PolicyKey:      policyKey,
			Name:           "Trace API policy",
		}); err != nil {
			t.Fatalf("create policy: %v", err)
		}
		const expression = `quota.state == "ACTIVE"`
		createdVersion, err := client.CreatePolicyVersion(ctx, &policyv1.CreatePolicyVersionRequest{
			PolicyKey:          policyKey,
			IdempotencyKey:     "trace-api-version-1",
			Version:            1,
			Expression:         expression,
			InputSchemaVersion: policy.ContextSchemaVersion,
		})
		if err != nil {
			t.Fatalf("create policy version: %v", err)
		}
		version := createdVersion.PolicyVersion
		payload, err := policy.CanonicalSnapshotPayload(
			policyKey, version.Version, expression, policy.ContextSchemaVersion, version.Checksum,
		)
		if err != nil {
			t.Fatalf("canonical snapshot payload: %v", err)
		}
		digest := sha256.Sum256(payload)
		if _, err := client.ActivatePolicyVersion(ctx, &policyv1.ActivatePolicyVersionRequest{
			PolicyKey:      policyKey,
			Version:        version.Version,
			IdempotencyKey: "trace-api-activate-1",
			Snapshot: &policyv1.SignedPolicySnapshot{
				Payload:            payload,
				PayloadChecksum:    digest[:],
				SignatureAlgorithm: "ed25519",
				SigningKeyId:       "trace-api-key",
				Signature:          ed25519.Sign(privateKey, payload),
				SignedAt:           timestamppb.New(time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)),
			},
		}); err != nil {
			t.Fatalf("activate policy version: %v", err)
		}
		approved, err := client.Eval(ctx, &policyv1.EvalRequest{
			IdempotencyKey:     "trace-api-eval-1",
			PolicyKey:          policyKey,
			Version:            1,
			InputSchemaVersion: policy.ContextSchemaVersion,
			Context:            &policyv1.EvalContext{Quota: &policyv1.EvalQuotaContext{State: "ACTIVE"}},
		})
		if err != nil {
			t.Fatalf("eval approved: %v", err)
		}
		rejected, err := client.Eval(ctx, &policyv1.EvalRequest{
			IdempotencyKey:     "trace-api-eval-2",
			PolicyKey:          policyKey,
			Version:            1,
			InputSchemaVersion: policy.ContextSchemaVersion,
			Context:            &policyv1.EvalContext{Quota: &policyv1.EvalQuotaContext{State: "DELIVERED"}},
		})
		if err != nil {
			t.Fatalf("eval rejected: %v", err)
		}

		all, err := client.ListEvalTraces(ctx, &policyv1.ListEvalTracesRequest{})
		if err != nil {
			t.Fatalf("list eval traces: %v", err)
		}
		if len(all.Traces) != 2 {
			t.Fatalf("eval traces len = %d, want 2", len(all.Traces))
		}
		byID := map[string]*policyv1.EvalTrace{}
		for _, trace := range all.Traces {
			byID[trace.Id] = trace
		}
		trace := byID[approved.TraceId]
		if trace == nil {
			t.Fatalf("approved trace %s missing", approved.TraceId)
		}
		if trace.PolicyKey != policyKey || trace.PolicyVersion != 1 ||
			trace.ReasonCode != commonv1.ReasonCode_REASON_CODE_POLICY_APPROVED ||
			len(trace.InputDigest) == 0 || trace.InputSummary == "" || trace.Result == "" ||
			trace.DurationUs < 0 || trace.SnapshotId == "" || trace.CreatedAt == nil {
			t.Errorf("approved eval trace = %+v", trace)
		}
		if byID[rejected.TraceId] == nil ||
			byID[rejected.TraceId].ReasonCode != commonv1.ReasonCode_REASON_CODE_POLICY_REJECTED {
			t.Errorf("rejected eval trace = %+v", byID[rejected.TraceId])
		}

		filtered, err := client.ListEvalTraces(ctx, &policyv1.ListEvalTracesRequest{
			PolicyKey: policyKey, PolicyVersion: 1,
			ReasonCode: commonv1.ReasonCode_REASON_CODE_POLICY_APPROVED,
		})
		if err != nil || len(filtered.Traces) != 1 || filtered.Traces[0].Id != approved.TraceId {
			t.Fatalf("filtered eval traces = %+v err=%v", filtered, err)
		}
		empty, err := client.ListEvalTraces(ctx, &policyv1.ListEvalTracesRequest{PolicyVersion: 9})
		if err != nil || len(empty.Traces) != 0 {
			t.Fatalf("empty eval traces = %+v err=%v", empty, err)
		}
		_, err = client.ListEvalTraces(ctx, &policyv1.ListEvalTracesRequest{PolicyVersion: -1})
		requireGRPCDetail(t, err, codes.InvalidArgument, "INVALID_ARGUMENT")
		_, err = client.ListEvalTraces(ctx, &policyv1.ListEvalTracesRequest{ReasonCode: commonv1.ReasonCode(99)})
		requireGRPCDetail(t, err, codes.InvalidArgument, "INVALID_ARGUMENT")

		resp, err := http.Get("http://" + server.HTTPAddr() + "/v1/policy-eval-traces?reason_code=REASON_CODE_POLICY_APPROVED&policy_version=1")
		if err != nil {
			t.Fatalf("REST list eval traces: %v", err)
		}
		body, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("REST eval traces status = %d: %s", resp.StatusCode, body)
		}
		var rest struct {
			Traces []struct {
				ID            string `json:"id"`
				ReasonCode    string `json:"reason_code"`
				PolicyVersion int32  `json:"policy_version"`
			} `json:"traces"`
		}
		if err := json.Unmarshal(body, &rest); err != nil {
			t.Fatalf("decode REST eval traces: %v (%s)", err, body)
		}
		if len(rest.Traces) != 1 || rest.Traces[0].ID != approved.TraceId ||
			rest.Traces[0].ReasonCode != "REASON_CODE_POLICY_APPROVED" ||
			rest.Traces[0].PolicyVersion != 1 {
			t.Fatalf("REST eval traces = %+v", rest.Traces)
		}
	})
}
