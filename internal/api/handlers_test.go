package api_test

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/durationpb"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/ugurkorkmaz/tranche/internal/api"
	commonv1 "github.com/ugurkorkmaz/tranche/internal/contracts/common/v1"
	ledgerv1 "github.com/ugurkorkmaz/tranche/internal/contracts/ledger/v1"
	policyv1 "github.com/ugurkorkmaz/tranche/internal/contracts/policy/v1"
	poolv1 "github.com/ugurkorkmaz/tranche/internal/contracts/pool/v1"
	runtimev1 "github.com/ugurkorkmaz/tranche/internal/contracts/runtime/v1"
	"github.com/ugurkorkmaz/tranche/internal/database"
	"github.com/ugurkorkmaz/tranche/internal/policy"
	"github.com/ugurkorkmaz/tranche/internal/pool"
)

func TestCoreServicesGRPC(t *testing.T) {
	db, _ := openAPITestPool(t)
	server, conn := startCoreAPIServer(t, db, api.Config{DemoMode: true})
	_ = server
	ctx := context.Background()
	if _, err := db.Exec(ctx, `
		INSERT INTO ledger.accounts (code, name, account_type, normal_balance, is_system)
		VALUES
			('api_asset', 'API asset', 'asset', 'debit', false),
			('api_liability', 'API liability', 'liability', 'credit', false)`); err != nil {
		t.Fatalf("insert api test accounts: %v", err)
	}

	t.Run("runtime service", func(t *testing.T) {
		client := runtimev1.NewRuntimeServiceClient(conn)
		clock, err := client.GetVirtualClock(ctx, &runtimev1.GetVirtualClockRequest{})
		if err != nil {
			t.Fatalf("get virtual clock: %v", err)
		}
		if clock.Clock == nil || clock.Clock.NowAt == nil {
			t.Fatalf("clock response = %+v", clock)
		}
		advanceReq := &runtimev1.AdvanceVirtualClockRequest{
			IdempotencyKey: "api-clock-1",
			AdvanceBy:      durationpb.New(time.Hour),
		}
		advanced, err := client.AdvanceVirtualClock(ctx, advanceReq)
		if err != nil {
			t.Fatalf("advance clock: %v", err)
		}
		if advanced.Clock.Tick != clock.Clock.Tick+1 ||
			!advanced.Clock.NowAt.AsTime().Equal(clock.Clock.NowAt.AsTime().Add(time.Hour)) {
			t.Errorf("advanced clock = %+v, before = %+v", advanced.Clock, clock.Clock)
		}
		replay, err := client.AdvanceVirtualClock(ctx, advanceReq)
		if err != nil {
			t.Fatalf("replay advance clock: %v", err)
		}
		if replay.Clock.Tick != advanced.Clock.Tick {
			t.Errorf("replay tick = %d, want %d", replay.Clock.Tick, advanced.Clock.Tick)
		}

		branch, err := client.CreateBranch(ctx, &runtimev1.CreateBranchRequest{
			IdempotencyKey: "api-branch-1",
			Code:           "API-BR-1",
			Name:           "API Branch",
		})
		if err != nil {
			t.Fatalf("create branch: %v", err)
		}
		if branch.Branch == nil || branch.Branch.Code != "API-BR-1" || !branch.Branch.Active {
			t.Errorf("branch = %+v", branch)
		}
		list, err := client.ListBranches(ctx, &runtimev1.ListBranchesRequest{})
		if err != nil {
			t.Fatalf("list branches: %v", err)
		}
		if len(list.Branches) != 1 || list.Branches[0].Id != branch.Branch.Id {
			t.Errorf("branches = %+v", list.Branches)
		}
	})

	t.Run("ledger service", func(t *testing.T) {
		client := ledgerv1.NewLedgerServiceClient(conn)
		req := &ledgerv1.PostTransactionRequest{
			IdempotencyKey: "api-ledger-1",
			Description:    "api posting",
			Currency:       &commonv1.CurrencySpec{Currency: "TRY", Scale: 2},
			PolicyVersion:  "v1",
			ReasonCode:     commonv1.ReasonCode_REASON_CODE_FUNDED_BY_RESERVE,
			Postings: []*ledgerv1.PostingInput{
				{AccountCode: "api_asset", Debit: 1000},
				{AccountCode: "api_liability", Credit: 1000},
			},
		}
		posted, err := client.PostTransaction(ctx, req)
		if err != nil {
			t.Fatalf("post transaction: %v", err)
		}
		if posted.Transaction == nil || posted.Transaction.Id == "" ||
			len(posted.Transaction.Entries) != 2 ||
			posted.Transaction.ReasonCode != commonv1.ReasonCode_REASON_CODE_FUNDED_BY_RESERVE {
			t.Fatalf("posted transaction = %+v", posted.Transaction)
		}
		replay, err := client.PostTransaction(ctx, req)
		if err != nil || replay.Transaction.Id != posted.Transaction.Id {
			t.Fatalf("replay post transaction = %+v err=%v", replay, err)
		}
		conflicting := &ledgerv1.PostTransactionRequest{
			IdempotencyKey: req.IdempotencyKey,
			Description:    req.Description,
			Currency:       req.Currency,
			PolicyVersion:  req.PolicyVersion,
			ReasonCode:     req.ReasonCode,
			Postings: []*ledgerv1.PostingInput{
				{AccountCode: "api_asset", Debit: 2000},
				{AccountCode: "api_liability", Credit: 2000},
			},
		}
		_, err = client.PostTransaction(ctx, conflicting)
		requireGRPCDetail(t, err, codes.AlreadyExists, "IDEMPOTENCY_CONFLICT")

		got, err := client.GetTransaction(ctx, &ledgerv1.GetTransactionRequest{TransactionId: posted.Transaction.Id})
		if err != nil || got.Transaction.Id != posted.Transaction.Id {
			t.Fatalf("get transaction = %+v err=%v", got, err)
		}
		accounts, err := client.ListAccounts(ctx, &ledgerv1.ListAccountsRequest{})
		if err != nil || len(accounts.Accounts) != 14 {
			t.Fatalf("list accounts len=%d err=%v", len(accounts.Accounts), err)
		}
	})

	t.Run("policy service", func(t *testing.T) {
		client := policyv1.NewPolicyServiceClient(conn)
		publicKey, privateKey, err := ed25519.GenerateKey(rand.Reader)
		if err != nil {
			t.Fatalf("generate key: %v", err)
		}
		registered, err := client.RegisterSigningKey(ctx, &policyv1.RegisterSigningKeyRequest{
			IdempotencyKey: "api-signing-key-1",
			Id:             "api-signing-key",
			Algorithm:      "ed25519",
			PublicKey:      publicKey,
		})
		if err != nil {
			t.Fatalf("register signing key: %v", err)
		}
		if registered.SigningKey.Status != policyv1.SigningKeyStatus_SIGNING_KEY_STATUS_ACTIVE {
			t.Errorf("signing key = %+v", registered.SigningKey)
		}
		keys, err := client.ListSigningKeys(ctx, &policyv1.ListSigningKeysRequest{})
		if err != nil || len(keys.SigningKeys) != 1 || keys.SigningKeys[0].Id != "api-signing-key" {
			t.Fatalf("list signing keys = %+v err=%v", keys, err)
		}
		created, err := client.CreatePolicy(ctx, &policyv1.CreatePolicyRequest{
			IdempotencyKey: "api-policy-1",
			PolicyKey:      "api.policy",
			Name:           "API policy",
		})
		if err != nil {
			t.Fatalf("create policy: %v", err)
		}
		if created.Policy.PolicyKey != "api.policy" ||
			created.Policy.Status != policyv1.PolicyStatus_POLICY_STATUS_DRAFT {
			t.Errorf("created policy = %+v", created.Policy)
		}
		expression := `quota.state == "ACTIVE"`
		versionResp, err := client.CreatePolicyVersion(ctx, &policyv1.CreatePolicyVersionRequest{
			PolicyKey:          "api.policy",
			IdempotencyKey:     "api-policy-version-1",
			Version:            1,
			Expression:         expression,
			InputSchemaVersion: policy.ContextSchemaVersion,
		})
		if err != nil {
			t.Fatalf("create policy version: %v", err)
		}
		version := versionResp.PolicyVersion
		payload, err := policy.CanonicalSnapshotPayload(
			"api.policy", version.Version, expression, policy.ContextSchemaVersion, version.Checksum,
		)
		if err != nil {
			t.Fatalf("canonical payload: %v", err)
		}
		digest := sha256.Sum256(payload)
		activated, err := client.ActivatePolicyVersion(ctx, &policyv1.ActivatePolicyVersionRequest{
			PolicyKey:      "api.policy",
			Version:        version.Version,
			IdempotencyKey: "api-activate-1",
			Snapshot: &policyv1.SignedPolicySnapshot{
				Payload:            payload,
				PayloadChecksum:    digest[:],
				SignatureAlgorithm: "ed25519",
				SigningKeyId:       "api-signing-key",
				Signature:          ed25519.Sign(privateKey, payload),
				SignedAt:           timestamppb.New(time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)),
			},
		})
		if err != nil {
			t.Fatalf("activate policy version: %v", err)
		}
		if activated.PolicyVersion.Status != policyv1.PolicyVersionStatus_POLICY_VERSION_STATUS_ACTIVE {
			t.Errorf("activated version = %+v", activated.PolicyVersion)
		}
		gotPolicy, err := client.GetPolicy(ctx, &policyv1.GetPolicyRequest{PolicyKey: "api.policy"})
		if err != nil || len(gotPolicy.Versions) != 1 || gotPolicy.Versions[0].Version != 1 {
			t.Fatalf("get policy = %+v err=%v", gotPolicy, err)
		}

		evalReq := &policyv1.EvalRequest{
			IdempotencyKey:     "api-eval-1",
			PolicyKey:          "api.policy",
			Version:            1,
			InputSchemaVersion: policy.ContextSchemaVersion,
			Context: &policyv1.EvalContext{
				Quota: &policyv1.EvalQuotaContext{State: "ACTIVE"},
			},
		}
		eval, err := client.Eval(ctx, evalReq)
		if err != nil {
			t.Fatalf("eval policy: %v", err)
		}
		if !eval.Result || eval.ReasonCode != commonv1.ReasonCode_REASON_CODE_POLICY_APPROVED ||
			eval.TraceId == "" || eval.PolicyVersion != "api.policy@1" {
			t.Errorf("eval response = %+v", eval)
		}
		replay, err := client.Eval(ctx, evalReq)
		if err != nil || replay.TraceId != eval.TraceId {
			t.Errorf("eval replay = %+v err=%v", replay, err)
		}
		conflictingEval := &policyv1.EvalRequest{
			IdempotencyKey:     "api-eval-1",
			PolicyKey:          "api.policy",
			Version:            1,
			InputSchemaVersion: policy.ContextSchemaVersion,
			Context: &policyv1.EvalContext{
				Quota: &policyv1.EvalQuotaContext{State: "DELIVERED"},
			},
		}
		_, err = client.Eval(ctx, conflictingEval)
		requireGRPCDetail(t, err, codes.AlreadyExists, "IDEMPOTENCY_CONFLICT")
	})

	t.Run("pool service", func(t *testing.T) {
		client := poolv1.NewPoolServiceClient(conn)
		createdPool, err := client.CreatePool(ctx, &poolv1.CreatePoolRequest{
			IdempotencyKey:   "api-pool-1",
			Code:             "API-POOL-1",
			Name:             "API Pool",
			Currency:         &commonv1.CurrencySpec{Currency: "TRY", Scale: 2},
			DeliveryStrategy: poolv1.DeliveryStrategy_DELIVERY_STRATEGY_LOTTERY,
			PolicyVersion:    "v1",
			StartsOn:         "2030-01-31",
			EndsOn:           "2031-01-31",
		})
		if err != nil {
			t.Fatalf("create pool: %v", err)
		}
		poolID := createdPool.Pool.Id
		if createdPool.Pool.Status != poolv1.PoolStatus_POOL_STATUS_DRAFT {
			t.Errorf("created pool = %+v", createdPool.Pool)
		}
		gotPool, err := client.GetPool(ctx, &poolv1.GetPoolRequest{PoolId: poolID})
		if err != nil || gotPool.Pool.Code != "API-POOL-1" {
			t.Fatalf("get pool = %+v err=%v", gotPool, err)
		}
		if err := database.WithTx(ctx, db, func(tx *database.Tx) error {
			_, err := pool.ActivatePool(ctx, tx, pool.PoolActionInput{
				IdempotencyKey: "api-activate-pool-1",
				PoolID:         poolID,
			})
			return err
		}); err != nil {
			t.Fatalf("activate pool: %v", err)
		}
		bindTestPoolPolicy(t, ctx, conn, poolID,
			policy.OperationAllocation, policy.OperationRevision, policy.OperationTransfer)

		quotaIDs := make([]string, 0, 2)
		for i, quotaNo := range []string{"Q-1", "Q-2"} {
			createdQuota, err := client.CreateQuota(ctx, &poolv1.CreateQuotaRequest{
				PoolId:            poolID,
				IdempotencyKey:    "api-quota-" + quotaNo,
				QuotaNo:           quotaNo,
				ParticipantId:     "11111111-1111-1111-1111-111111111111",
				TargetAmount:      &commonv1.Money{Currency: "TRY", Scale: 2, Amount: 12000},
				InstallmentAmount: &commonv1.Money{Currency: "TRY", Scale: 2, Amount: 1000},
				InstallmentCount:  12,
				TargetPeriod:      3,
				DeliveryStrategy:  poolv1.DeliveryStrategy_DELIVERY_STRATEGY_SEQUENTIAL,
				PolicyVersion:     "v1",
			})
			if err != nil {
				t.Fatalf("create quota %s: %v", quotaNo, err)
			}
			quotaIDs = append(quotaIDs, createdQuota.Quota.Id)
			if createdQuota.Quota.State != poolv1.QuotaState_QUOTA_STATE_PENDING {
				t.Errorf("quota %d state = %s", i, createdQuota.Quota.State)
			}
			if err := database.WithTx(ctx, db, func(tx *database.Tx) error {
				_, err := pool.TransitionQuotaState(ctx, tx, pool.QuotaTransitionInput{
					IdempotencyKey: "api-active-quota-" + quotaNo,
					QuotaID:        createdQuota.Quota.Id,
					TargetState:    pool.QuotaStateActive,
				})
				return err
			}); err != nil {
				t.Fatalf("activate quota %s: %v", quotaNo, err)
			}
		}
		gotQuota, err := client.GetQuota(ctx, &poolv1.GetQuotaRequest{QuotaId: quotaIDs[0]})
		if err != nil || gotQuota.Quota.QuotaNo != "Q-1" {
			t.Fatalf("get quota = %+v err=%v", gotQuota, err)
		}

		draw, err := client.RunDraw(ctx, &poolv1.RunDrawRequest{
			PoolId:         poolID,
			IdempotencyKey: "api-draw-1",
			Period:         3,
			DrawNo:         1,
			Seed:           []byte("0123456789abcdef"),
			Algorithm:      pool.LotteryAlgorithmSHA256FisherYates,
			PolicyVersion:  "v1",
		})
		if err != nil {
			t.Fatalf("run draw: %v", err)
		}
		if draw.Draw == nil || len(draw.Draw.Entries) != 2 ||
			draw.Draw.ReasonCode != commonv1.ReasonCode_REASON_CODE_LOTTERY_DRAW {
			t.Fatalf("draw = %+v", draw.Draw)
		}

		allocation, err := client.CreateAllocation(ctx, &poolv1.CreateAllocationRequest{
			IdempotencyKey: "api-allocation-1",
			Plan: &poolv1.AllocationPlan{
				QuotaId:       quotaIDs[0],
				Period:        4,
				Amount:        &commonv1.Money{Currency: "TRY", Scale: 2, Amount: 1000},
				FundingMix:    &poolv1.FundingMix{Hold: &commonv1.Money{Currency: "TRY", Scale: 2, Amount: 1000}},
				PolicyVersion: "v1",
				ReasonCode:    commonv1.ReasonCode_REASON_CODE_SEQUENTIAL_DELIVERY,
			},
		})
		if err != nil {
			t.Fatalf("create allocation: %v", err)
		}
		if allocation.Allocation.State != poolv1.AllocationState_ALLOCATION_STATE_DRAFT ||
			allocation.Allocation.Plan.ReasonCode != commonv1.ReasonCode_REASON_CODE_SEQUENTIAL_DELIVERY ||
			allocation.Allocation.Plan.FundingMix.Hold.Amount != 1000 ||
			allocation.EvaluationTraceId == "" {
			t.Errorf("allocation = %+v trace=%q", allocation.Allocation, allocation.EvaluationTraceId)
		}

		revision, err := client.ReviseQuota(ctx, &poolv1.ReviseQuotaRequest{
			QuotaId:              quotaIDs[0],
			IdempotencyKey:       "api-revision-1",
			EffectivePeriod:      3,
			NewTargetAmount:      &commonv1.Money{Currency: "TRY", Scale: 2, Amount: 14500},
			NewInstallmentAmount: &commonv1.Money{Currency: "TRY", Scale: 2, Amount: 1250},
			NewTermMonths:        12,
			PolicyVersion:        "v1",
		})
		if err != nil {
			t.Fatalf("revise quota: %v", err)
		}
		if revision.Revision.OldTargetAmount.Amount != 12000 ||
			revision.Revision.NewTargetAmount.Amount != 14500 ||
			revision.Quota.TargetAmount.Amount != 14500 ||
			revision.Quota.InstallmentAmount.Amount != 1250 ||
			revision.EvaluationTraceId == "" {
			t.Errorf("revision = %+v quota=%+v trace=%q",
				revision.Revision, revision.Quota, revision.EvaluationTraceId)
		}

		if _, err := db.Exec(ctx, `UPDATE pool.quotas SET paid_amount = 5000 WHERE id = $1::uuid`, quotaIDs[0]); err != nil {
			t.Fatalf("set paid amount: %v", err)
		}
		exit, err := client.RequestExit(ctx, &poolv1.RequestExitRequest{
			QuotaId:            quotaIDs[0],
			IdempotencyKey:     "api-exit-1",
			SettlementMode:     poolv1.SettlementMode_SETTLEMENT_MODE_INSTALLMENTS,
			InstallmentTrigger: poolv1.InstallmentTrigger_INSTALLMENT_TRIGGER_FIXED_DATE,
			MaxMonths:          1,
			PrincipalBase:      &commonv1.Money{Currency: "TRY", Scale: 2, Amount: 5000},
			WithheldAmount:     &commonv1.Money{Currency: "TRY", Scale: 2, Amount: 0},
			SettlementAmount:   &commonv1.Money{Currency: "TRY", Scale: 2, Amount: 5000},
			PolicyVersion:      "v1",
		})
		if err != nil {
			t.Fatalf("request exit: %v", err)
		}
		if exit.Exit.State != poolv1.ExitState_EXIT_STATE_REQUESTED ||
			exit.Exit.PrincipalBase.Amount != 5000 || len(exit.Exit.Installments) != 1 {
			t.Errorf("exit = %+v", exit.Exit)
		}

		receiver := "22222222-2222-2222-2222-222222222222"
		transfer, err := client.TransferQuota(ctx, &poolv1.TransferQuotaRequest{
			QuotaId:         quotaIDs[1],
			IdempotencyKey:  "api-transfer-1",
			ToParticipantId: receiver,
			TransferFee:     &commonv1.Money{Currency: "TRY", Scale: 2, Amount: 0},
			FeePayer:        poolv1.TransferFeePayer_TRANSFER_FEE_PAYER_NONE,
			PolicyVersion:   "v1",
		})
		if err != nil {
			t.Fatalf("transfer quota: %v", err)
		}
		if transfer.Transfer.State != poolv1.TransferState_TRANSFER_STATE_COMPLETED ||
			transfer.Transfer.ReasonCode != commonv1.ReasonCode_REASON_CODE_TRANSFER ||
			transfer.Quota.ParticipantId != receiver || transfer.EvaluationTraceId == "" {
			t.Errorf("transfer = %+v quota=%+v trace=%q",
				transfer.Transfer, transfer.Quota, transfer.EvaluationTraceId)
		}
	})
}

func TestGatewayCoreRoutes(t *testing.T) {
	db, _ := openAPITestPool(t)
	server, _ := startCoreAPIServer(t, db, api.Config{})
	baseURL := "http://" + server.HTTPAddr()

	resp, err := http.Post(baseURL+"/v1/branches", "application/json", strings.NewReader(
		`{"idempotency_key":"http-branch-1","code":"HTTP-BR-1","name":"HTTP Branch"}`,
	))
	if err != nil {
		t.Fatalf("post branch: %v", err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"code":"HTTP-BR-1"`) {
		t.Fatalf("post branch = %d %s", resp.StatusCode, body)
	}

	conflictResp, err := http.Post(baseURL+"/v1/branches", "application/json", strings.NewReader(
		`{"idempotency_key":"http-branch-1","code":"HTTP-BR-1","name":"Changed"}`,
	))
	if err != nil {
		t.Fatalf("conflicting post branch: %v", err)
	}
	body, _ = io.ReadAll(conflictResp.Body)
	conflictResp.Body.Close()
	if conflictResp.StatusCode != http.StatusConflict || !strings.Contains(string(body), `"reason_code":"IDEMPOTENCY_CONFLICT"`) {
		t.Fatalf("conflict branch = %d %s", conflictResp.StatusCode, body)
	}

	clockResp, err := http.Get(baseURL + "/v1/runtime/clock")
	if err != nil {
		t.Fatalf("get clock: %v", err)
	}
	body, _ = io.ReadAll(clockResp.Body)
	clockResp.Body.Close()
	if clockResp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"tick"`) {
		t.Fatalf("get clock = %d %s", clockResp.StatusCode, body)
	}

	missingKeyResp, err := http.Post(baseURL+"/v1/pools", "application/json", bytes.NewBufferString(
		`{"code":"HTTP-POOL","name":"Pool","currency":{"currency":"TRY","scale":2},"delivery_strategy":"DELIVERY_STRATEGY_SEQUENTIAL","policy_version":"v1"}`,
	))
	if err != nil {
		t.Fatalf("post pool without key: %v", err)
	}
	body, _ = io.ReadAll(missingKeyResp.Body)
	missingKeyResp.Body.Close()
	if missingKeyResp.StatusCode != http.StatusBadRequest ||
		!strings.Contains(string(body), `"code":"MISSING_IDEMPOTENCY_KEY"`) ||
		!strings.Contains(string(body), `"reason_code":"REQUEST_VALIDATION_FAILED"`) {
		t.Fatalf("missing key response = %d %s", missingKeyResp.StatusCode, body)
	}
}

func TestGatewayAuthHeaders(t *testing.T) {
	db, _ := openAPITestPool(t)
	server, _ := startCoreAPIServer(t, db, api.Config{
		AuthMode:      api.AuthModeJWT,
		JWTIssuer:     testJWTIssuer,
		JWTAudience:   testJWTAudience,
		JWTHMACSecret: testJWTSecret,
		DemoMode:      true,
	})
	baseURL := "http://" + server.HTTPAddr()
	now := time.Now().Unix()
	token := signHS256Token(t, testJWTSecret, "HS256", map[string]any{
		"sub": "member-http", "participant_id": "11111111-1111-1111-1111-111111111111",
		"iss": testJWTIssuer, "aud": testJWTAudience,
		"exp": now + 3600, "role": "member",
	})

	resp, err := http.Get(baseURL + "/v1/runtime/clock")
	if err != nil {
		t.Fatalf("unauthenticated clock: %v", err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized || !strings.Contains(string(body), `"code":"UNAUTHENTICATED"`) {
		t.Fatalf("unauthenticated response = %d %s", resp.StatusCode, body)
	}

	req, _ := http.NewRequest(http.MethodGet, baseURL+"/v1/runtime/clock", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("authenticated clock: %v", err)
	}
	body, _ = io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"now_at"`) {
		t.Fatalf("authenticated response = %d %s", resp.StatusCode, body)
	}

	poolReq, _ := http.NewRequest(http.MethodPost, baseURL+"/v1/pools", strings.NewReader(
		`{"idempotency_key":"http-member-pool","code":"NOPE","name":"Nope","currency":{"currency":"TRY","scale":2},"delivery_strategy":"DELIVERY_STRATEGY_SEQUENTIAL","policy_version":"v1"}`,
	))
	poolReq.Header.Set("Content-Type", "application/json")
	poolReq.Header.Set("Authorization", "Bearer "+token)
	resp, err = http.DefaultClient.Do(poolReq)
	if err != nil {
		t.Fatalf("member create pool: %v", err)
	}
	body, _ = io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden || !strings.Contains(string(body), `"code":"PERMISSION_DENIED"`) {
		var generic map[string]any
		_ = json.Unmarshal(body, &generic)
		t.Fatalf("member create pool = %d %s", resp.StatusCode, body)
	}
}

func startCoreAPIServer(t *testing.T, db *pgxpool.Pool, cfg api.Config) (*api.Server, *grpc.ClientConn) {
	t.Helper()
	cfg.GRPCAddr = "127.0.0.1:0"
	cfg.HTTPAddr = "127.0.0.1:0"
	cfg.RequestTimeout = 5 * time.Second
	if cfg.AuthMode == "" {
		cfg.AuthMode = api.AuthModeDisabled
	}
	server, err := api.NewServer(cfg, db)
	if err != nil {
		t.Fatalf("new API server: %v", err)
	}
	if err := server.Start(); err != nil {
		t.Fatalf("start API server: %v", err)
	}
	t.Cleanup(func() {
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := server.Shutdown(shutdownCtx); err != nil {
			t.Errorf("shutdown API server: %v", err)
		}
	})
	conn, err := grpc.NewClient(server.GRPCAddr(), grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		t.Fatalf("dial API server: %v", err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	return server, conn
}

func requireGRPCDetail(t *testing.T, err error, code codes.Code, detailCode string) {
	t.Helper()
	st, ok := status.FromError(err)
	if !ok {
		t.Fatalf("error = %v, want gRPC status", err)
	}
	if st.Code() != code {
		t.Fatalf("status code = %s, want %s: %s", st.Code(), code, st.Message())
	}
	detail := errorDetail(t, st)
	if detail.Code != detailCode {
		t.Fatalf("detail code = %s, want %s", detail.Code, detailCode)
	}
}
