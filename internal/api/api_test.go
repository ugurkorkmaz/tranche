package api_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	gatewayruntime "github.com/grpc-ecosystem/grpc-gateway/v2/runtime"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	"github.com/ugurkorkmaz/tranche/internal/api"
	"github.com/ugurkorkmaz/tranche/internal/collateral"
	commonv1 "github.com/ugurkorkmaz/tranche/internal/contracts/common/v1"
	poolv1 "github.com/ugurkorkmaz/tranche/internal/contracts/pool/v1"
	runtimev1 "github.com/ugurkorkmaz/tranche/internal/contracts/runtime/v1"
	"github.com/ugurkorkmaz/tranche/internal/database"
	"github.com/ugurkorkmaz/tranche/internal/ledger"
	"github.com/ugurkorkmaz/tranche/internal/policy"
	"github.com/ugurkorkmaz/tranche/internal/pool"
	runtimepkg "github.com/ugurkorkmaz/tranche/internal/runtime"
	"github.com/ugurkorkmaz/tranche/internal/testutil"
)

func TestConfigFromEnv(t *testing.T) {
	t.Setenv("TRANCHE_DATABASE_URL", "postgres://user:pass@localhost:5432/tranche")
	t.Setenv("TRANCHE_SIM_DATABASE_URL", "")
	t.Setenv("TRANCHE_GRPC_ADDR", "")
	t.Setenv("TRANCHE_HTTP_ADDR", "")
	t.Setenv("TRANCHE_REQUEST_TIMEOUT", "")
	t.Setenv("TRANCHE_DEMO_MODE", "")
	t.Setenv("TRANCHE_AUTH_MODE", "")
	t.Setenv("TRANCHE_JWT_ISSUER", "")
	t.Setenv("TRANCHE_JWT_AUDIENCE", "")
	t.Setenv("TRANCHE_JWT_HMAC_SECRET", "")
	t.Setenv("TRANCHE_JWT_PUBLIC_KEY_PEM", "")
	t.Setenv("TRANCHE_CORS_ORIGINS", "")
	cfg, err := api.ConfigFromEnv()
	if err != nil {
		t.Fatalf("config from env: %v", err)
	}
	if cfg.GRPCAddr != "127.0.0.1:50051" || cfg.HTTPAddr != "127.0.0.1:8080" ||
		cfg.RequestTimeout != 15*time.Second || cfg.DemoMode ||
		cfg.SimDatabaseURL != "" ||
		cfg.AuthMode != api.AuthModeDisabled ||
		len(cfg.CORSAllowedOrigins) != 0 {
		t.Errorf("default config = %+v", cfg)
	}

	t.Setenv("TRANCHE_GRPC_ADDR", "127.0.0.1:9000")
	t.Setenv("TRANCHE_HTTP_ADDR", "127.0.0.1:9001")
	t.Setenv("TRANCHE_REQUEST_TIMEOUT", "3s")
	t.Setenv("TRANCHE_DEMO_MODE", "true")
	t.Setenv("TRANCHE_SIM_DATABASE_URL", "postgres://user:pass@localhost:5432/tranche_sim?sslmode=disable")
	t.Setenv("TRANCHE_CORS_ORIGINS", "https://app.example.com, https://admin.example.com/")
	cfg, err = api.ConfigFromEnv()
	if err != nil {
		t.Fatalf("custom config from env: %v", err)
	}
	if cfg.GRPCAddr != "127.0.0.1:9000" || cfg.HTTPAddr != "127.0.0.1:9001" ||
		cfg.RequestTimeout != 3*time.Second || !cfg.DemoMode ||
		cfg.SimDatabaseURL != "postgres://user:pass@localhost:5432/tranche_sim?sslmode=disable" ||
		len(cfg.CORSAllowedOrigins) != 2 ||
		cfg.CORSAllowedOrigins[0] != "https://app.example.com" ||
		cfg.CORSAllowedOrigins[1] != "https://admin.example.com" {
		t.Errorf("custom config = %+v", cfg)
	}
	t.Setenv("TRANCHE_CORS_ORIGINS", "https://app.example.com/path")
	if _, err := api.ConfigFromEnv(); err == nil {
		t.Error("invalid CORS origin error = nil, want error")
	}
	t.Setenv("TRANCHE_CORS_ORIGINS", "*")

	t.Setenv("TRANCHE_DATABASE_URL", "")
	if _, err := api.ConfigFromEnv(); err == nil {
		t.Error("missing database url error = nil, want error")
	}
	t.Setenv("TRANCHE_DATABASE_URL", "postgres://example/db")
	t.Setenv("TRANCHE_REQUEST_TIMEOUT", "soon")
	if _, err := api.ConfigFromEnv(); err == nil {
		t.Error("invalid timeout error = nil, want error")
	}
	t.Setenv("TRANCHE_REQUEST_TIMEOUT", "1s")
	t.Setenv("TRANCHE_DEMO_MODE", "maybe")
	if _, err := api.ConfigFromEnv(); err == nil {
		t.Error("invalid demo mode error = nil, want error")
	}
}

func TestIsMutationMethod(t *testing.T) {
	cases := []struct {
		method string
		want   bool
	}{
		{"/tranche.pool.v1.PoolService/CreatePool", true},
		{"/tranche.pool.v1.PoolService/GetPool", false},
		{"/tranche.policy.v1.PolicyService/Eval", true},
		{"/tranche.runtime.v1.RuntimeService/GetVirtualClock", false},
		{"/grpc.health.v1.Health/Check", false},
	}
	for _, tc := range cases {
		if got := api.IsMutationMethod(tc.method); got != tc.want {
			t.Errorf("IsMutationMethod(%s) = %v, want %v", tc.method, got, tc.want)
		}
	}
}

func TestErrorMapping(t *testing.T) {
	cases := []struct {
		name      string
		err       error
		code      codes.Code
		errorCode string
		reason    commonv1.ReasonCode
		message   string
	}{
		{
			name:      "idempotency conflict",
			err:       ledger.ErrIdempotencyConflict,
			code:      codes.AlreadyExists,
			errorCode: "IDEMPOTENCY_CONFLICT",
			reason:    commonv1.ReasonCode_REASON_CODE_IDEMPOTENCY_CONFLICT,
			message:   "idempotency key reused with a different request",
		},
		{
			name:      "pool not found",
			err:       pool.ErrPoolNotFound,
			code:      codes.NotFound,
			errorCode: "NOT_FOUND",
			reason:    commonv1.ReasonCode_REASON_CODE_UNSPECIFIED,
			message:   pool.ErrPoolNotFound.Error(),
		},
		{
			name:      "invalid input",
			err:       fmt.Errorf("%w: bad field", pool.ErrInvalidInput),
			code:      codes.InvalidArgument,
			errorCode: "INVALID_ARGUMENT",
			reason:    commonv1.ReasonCode_REASON_CODE_REQUEST_VALIDATION_FAILED,
			message:   "pool: invalid input: bad field",
		},
		{
			name:      "policy rejected",
			err:       fmt.Errorf("%w: rule@1", pool.ErrPolicyRejected),
			code:      codes.FailedPrecondition,
			errorCode: "POLICY_REJECTED",
			reason:    commonv1.ReasonCode_REASON_CODE_POLICY_REJECTED,
			message:   "pool: policy rejected command: rule@1",
		},
		{
			name:      "policy limit",
			err:       fmt.Errorf("%w: cost", policy.ErrLimitExceeded),
			code:      codes.ResourceExhausted,
			errorCode: "POLICY_LIMIT_EXCEEDED",
			reason:    commonv1.ReasonCode_REASON_CODE_REQUEST_VALIDATION_FAILED,
			message:   "policy: limit exceeded: cost",
		},
		{
			name:      "collateral blocked",
			err:       collateral.ErrCollateralBlocked,
			code:      codes.FailedPrecondition,
			errorCode: "FAILED_PRECONDITION",
			reason:    commonv1.ReasonCode_REASON_CODE_UNSPECIFIED,
			message:   collateral.ErrCollateralBlocked.Error(),
		},
		{
			name:      "runtime outbox not found",
			err:       runtimepkg.ErrOutboxEventNotFound,
			code:      codes.NotFound,
			errorCode: "NOT_FOUND",
			reason:    commonv1.ReasonCode_REASON_CODE_UNSPECIFIED,
			message:   runtimepkg.ErrOutboxEventNotFound.Error(),
		},
		{
			name:      "policy binding not found",
			err:       fmt.Errorf("%w: pool/ALLOCATION", policy.ErrBindingNotFound),
			code:      codes.NotFound,
			errorCode: "NOT_FOUND",
			reason:    commonv1.ReasonCode_REASON_CODE_UNSPECIFIED,
			message:   "policy: policy binding not found: pool/ALLOCATION",
		},
		{
			name:      "policy binding pool not found",
			err:       fmt.Errorf("%w: pool-id", policy.ErrBindingPoolNotFound),
			code:      codes.NotFound,
			errorCode: "NOT_FOUND",
			reason:    commonv1.ReasonCode_REASON_CODE_UNSPECIFIED,
			message:   "policy: binding pool not found: pool-id",
		},
		{
			name:      "policy version not bindable",
			err:       fmt.Errorf("%w: draft", policy.ErrPolicyVersionNotBindable),
			code:      codes.FailedPrecondition,
			errorCode: "FAILED_PRECONDITION",
			reason:    commonv1.ReasonCode_REASON_CODE_UNSPECIFIED,
			message:   "policy: policy version is not bindable: draft",
		},
		{
			name:      "policy binding context unavailable",
			err:       fmt.Errorf("%w: pool.available_pool_cash", policy.ErrPolicyContextUnavailable),
			code:      codes.FailedPrecondition,
			errorCode: "FAILED_PRECONDITION",
			reason:    commonv1.ReasonCode_REASON_CODE_UNSPECIFIED,
			message:   "policy: required bound policy context is unavailable: pool.available_pool_cash",
		},
		{
			name:      "invalid policy binding operation",
			err:       fmt.Errorf("%w: %q", policy.ErrInvalidOperation, "BAD"),
			code:      codes.InvalidArgument,
			errorCode: "INVALID_ARGUMENT",
			reason:    commonv1.ReasonCode_REASON_CODE_REQUEST_VALIDATION_FAILED,
			message:   `policy: invalid binding operation: "BAD"`,
		},
		{
			name:      "runtime outbox claim active",
			err:       fmt.Errorf("%w: event-1 is claimed by \"worker-a\" until 2026-01-01T00:00:00Z; retry after the claim expires", runtimepkg.ErrOutboxClaimActive),
			code:      codes.FailedPrecondition,
			errorCode: "OUTBOX_CLAIM_ACTIVE",
			reason:    commonv1.ReasonCode_REASON_CODE_UNSPECIFIED,
			message:   "runtime: outbox event has an active claim: event-1 is claimed by \"worker-a\" until 2026-01-01T00:00:00Z; retry after the claim expires",
		},
		{
			name:      "invalid participation fee",
			err:       fmt.Errorf("%w: participation_fee_bps must be between 0 and 10000", pool.ErrInvalidFee),
			code:      codes.InvalidArgument,
			errorCode: "INVALID_ARGUMENT",
			reason:    commonv1.ReasonCode_REASON_CODE_REQUEST_VALIDATION_FAILED,
			message:   "pool: invalid participation fee: participation_fee_bps must be between 0 and 10000",
		},
		{
			name:      "no eligible quotas",
			err:       pool.ErrNoEligibleQuotas,
			code:      codes.FailedPrecondition,
			errorCode: "FAILED_PRECONDITION",
			reason:    commonv1.ReasonCode_REASON_CODE_UNSPECIFIED,
			message:   pool.ErrNoEligibleQuotas.Error(),
		},
		{
			name:      "collateral not verified",
			err:       fmt.Errorf("%w: gate rejected", pool.ErrCollateralNotVerified),
			code:      codes.FailedPrecondition,
			errorCode: "FAILED_PRECONDITION",
			reason:    commonv1.ReasonCode_REASON_CODE_UNSPECIFIED,
			message:   "pool: transfer collateral not verified: gate rejected",
		},
		{
			name:      "policy evaluation failed",
			err:       fmt.Errorf("%w: result type int is not bool", policy.ErrEvaluationFailed),
			code:      codes.FailedPrecondition,
			errorCode: "FAILED_PRECONDITION",
			reason:    commonv1.ReasonCode_REASON_CODE_UNSPECIFIED,
			message:   "policy: evaluation failed: result type int is not bool",
		},
		{
			name:      "internal hides details",
			err:       errors.New("secret database detail"),
			code:      codes.Internal,
			errorCode: "INTERNAL",
			reason:    commonv1.ReasonCode_REASON_CODE_UNSPECIFIED,
			message:   "internal error",
		},
		{
			name:      "deadline",
			err:       context.DeadlineExceeded,
			code:      codes.DeadlineExceeded,
			errorCode: "DEADLINE_EXCEEDED",
			reason:    commonv1.ReasonCode_REASON_CODE_UNSPECIFIED,
			message:   "request deadline exceeded",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			mapped := api.MapError(tc.err, "req-9", "idem-9")
			st, ok := status.FromError(mapped)
			if !ok {
				t.Fatalf("mapped error is not a status: %v", mapped)
			}
			if st.Code() != tc.code || st.Message() != tc.message {
				t.Errorf("status = %s %q, want %s %q", st.Code(), st.Message(), tc.code, tc.message)
			}
			detail := errorDetail(t, st)
			if detail.Code != tc.errorCode || detail.ReasonCode != tc.reason ||
				detail.RequestId != "req-9" || detail.IdempotencyKey != "idem-9" {
				t.Errorf("error detail = %+v", detail)
			}
		})
	}
}

func TestIdempotencyGuardAndTransactionInterceptor(t *testing.T) {
	db, _ := openAPITestPool(t)
	ctx := context.Background()
	interceptor := api.UnaryServerInterceptor(db, 5*time.Second)

	t.Run("missing idempotency key rejects mutation", func(t *testing.T) {
		ctx := metadata.NewIncomingContext(ctx, metadata.Pairs("x-request-id", "req-1"))
		_, err := interceptor(ctx, &poolv1.CreatePoolRequest{}, &grpc.UnaryServerInfo{
			FullMethod: "/tranche.pool.v1.PoolService/CreatePool",
		}, func(context.Context, any) (any, error) {
			t.Error("handler called without idempotency key")
			return nil, nil
		})
		st, _ := status.FromError(err)
		if st.Code() != codes.InvalidArgument {
			t.Fatalf("status code = %s, want InvalidArgument", st.Code())
		}
		detail := errorDetail(t, st)
		if detail.Code != "MISSING_IDEMPOTENCY_KEY" ||
			detail.ReasonCode != commonv1.ReasonCode_REASON_CODE_REQUEST_VALIDATION_FAILED ||
			detail.RequestId != "req-1" {
			t.Errorf("missing key detail = %+v", detail)
		}
	})

	t.Run("read method does not require key and runs in transaction", func(t *testing.T) {
		called := false
		resp, err := interceptor(ctx, &poolv1.GetPoolRequest{}, &grpc.UnaryServerInfo{
			FullMethod: "/tranche.pool.v1.PoolService/GetPool",
		}, func(ctx context.Context, _ any) (any, error) {
			called = true
			tx, ok := api.TxFromContext(ctx)
			if !ok {
				t.Error("transaction missing from handler context")
				return nil, context.Canceled
			}
			loaded, err := readClock(ctx, tx)
			if err != nil {
				return nil, err
			}
			if loaded.Tick < 0 {
				t.Errorf("clock tick = %d", loaded.Tick)
			}
			return "read-ok", nil
		})
		if err != nil {
			t.Fatalf("read interceptor call: %v", err)
		}
		if !called || resp != "read-ok" {
			t.Errorf("read response = %v called=%v", resp, called)
		}
	})

	t.Run("mutation forwards idempotency key and request context", func(t *testing.T) {
		ctx := metadata.NewIncomingContext(ctx, metadata.Pairs("x-request-id", "req-2"))
		_, err := interceptor(ctx, &poolv1.CreatePoolRequest{IdempotencyKey: "key-2"}, &grpc.UnaryServerInfo{
			FullMethod: "/tranche.pool.v1.PoolService/CreatePool",
		}, func(ctx context.Context, _ any) (any, error) {
			if got := api.IdempotencyKeyFromContext(ctx); got != "key-2" {
				t.Errorf("idempotency key in context = %q, want key-2", got)
			}
			if got := api.RequestIDFromContext(ctx); got != "req-2" {
				t.Errorf("request id in context = %q, want req-2", got)
			}
			return "mutation-ok", nil
		})
		if err != nil {
			t.Fatalf("mutation interceptor call: %v", err)
		}
	})

	t.Run("handler error rolls back transaction and maps error", func(t *testing.T) {
		_, err := interceptor(ctx, &poolv1.CreatePoolRequest{IdempotencyKey: "key-rollback"}, &grpc.UnaryServerInfo{
			FullMethod: "/tranche.pool.v1.PoolService/CreatePool",
		}, func(ctx context.Context, _ any) (any, error) {
			tx, ok := api.TxFromContext(ctx)
			if !ok {
				t.Error("transaction missing from handler context")
				return nil, context.Canceled
			}
			if _, err := runtimepkg.WriteAuditLogInCommand(ctx, tx, runtimepkg.AuditLogInput{
				ActorRef:   "test",
				Action:     "ROLLED_BACK",
				EntityType: "pool",
			}); err != nil {
				return nil, err
			}
			return nil, fmt.Errorf("%w: invalid", pool.ErrInvalidInput)
		})
		st, _ := status.FromError(err)
		if st.Code() != codes.InvalidArgument {
			t.Fatalf("status code = %s, want InvalidArgument", st.Code())
		}
		detail := errorDetail(t, st)
		if detail.Code != "INVALID_ARGUMENT" ||
			detail.ReasonCode != commonv1.ReasonCode_REASON_CODE_REQUEST_VALIDATION_FAILED ||
			detail.IdempotencyKey != "key-rollback" {
			t.Errorf("handler error detail = %+v", detail)
		}
		var count int
		if err := db.QueryRow(ctx, `SELECT count(*) FROM runtime.audit_logs WHERE action = 'ROLLED_BACK'`).Scan(&count); err != nil {
			t.Fatalf("count rolled back audit rows: %v", err)
		}
		if count != 0 {
			t.Errorf("rolled back audit rows = %d, want 0", count)
		}
	})

	t.Run("successful handler commits transaction", func(t *testing.T) {
		_, err := interceptor(ctx, &poolv1.CreatePoolRequest{IdempotencyKey: "key-commit"}, &grpc.UnaryServerInfo{
			FullMethod: "/tranche.pool.v1.PoolService/CreatePool",
		}, func(ctx context.Context, _ any) (any, error) {
			tx, _ := api.TxFromContext(ctx)
			_, err := runtimepkg.WriteAuditLogInCommand(ctx, tx, runtimepkg.AuditLogInput{
				ActorRef:   "test",
				Action:     "COMMITTED",
				EntityType: "pool",
			})
			return "ok", err
		})
		if err != nil {
			t.Fatalf("commit handler: %v", err)
		}
		var count int
		if err := db.QueryRow(ctx, `SELECT count(*) FROM runtime.audit_logs WHERE action = 'COMMITTED'`).Scan(&count); err != nil {
			t.Fatalf("count committed audit rows: %v", err)
		}
		if count != 1 {
			t.Errorf("committed audit rows = %d, want 1", count)
		}
	})

	t.Run("health method bypasses idempotency and transaction", func(t *testing.T) {
		_, err := interceptor(ctx, &runtimev1.GetVirtualClockRequest{}, &grpc.UnaryServerInfo{
			FullMethod: "/grpc.health.v1.Health/Check",
		}, func(ctx context.Context, _ any) (any, error) {
			if _, ok := api.TxFromContext(ctx); ok {
				t.Error("health handler unexpectedly received a transaction")
			}
			return "healthy", nil
		})
		if err != nil {
			t.Fatalf("health interceptor call: %v", err)
		}
	})
}

func TestGatewayHTTPErrorHandler(t *testing.T) {
	mux := gatewayruntime.NewServeMux(gatewayruntime.WithErrorHandler(api.HTTPErrorHandler))

	req := httptest.NewRequest(http.MethodGet, "/fail", nil)
	rec := httptest.NewRecorder()
	api.HTTPErrorHandler(req.Context(), mux, nil, rec, req, api.MapError(ledger.ErrIdempotencyConflict, "req-http", "idem-http"))
	if rec.Code != http.StatusConflict {
		t.Fatalf("conflict status = %d, want 409: %s", rec.Code, rec.Body.String())
	}
	if got := rec.Header().Get("Content-Type"); got != "application/json" {
		t.Errorf("content-type = %q, want application/json", got)
	}
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode error body: %v", err)
	}
	if body["code"] != "IDEMPOTENCY_CONFLICT" || body["reason_code"] != "IDEMPOTENCY_CONFLICT" ||
		body["request_id"] != "req-http" || body["idempotency_key"] != "idem-http" ||
		body["message"] == "" {
		t.Errorf("error body = %+v", body)
	}

	req = httptest.NewRequest(http.MethodPost, "/missing-key", nil)
	req.Header.Set("X-Request-Id", "req-header")
	rec = httptest.NewRecorder()
	api.HTTPErrorHandler(
		req.Context(), mux, nil, rec, req,
		api.MapError(fmt.Errorf("%w: idempotency_key is required", pool.ErrInvalidInput), "", ""),
	)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("validation status = %d, want 400: %s", rec.Code, rec.Body.String())
	}
	body = nil
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode validation body: %v", err)
	}
	if body["code"] != "INVALID_ARGUMENT" ||
		body["reason_code"] != "REQUEST_VALIDATION_FAILED" ||
		body["request_id"] != "req-header" {
		t.Errorf("validation body = %+v", body)
	}

	restCases := []struct {
		name   string
		err    error
		code   string
		status int
	}{
		{
			name:   "outbox claim active",
			err:    fmt.Errorf("%w: claimed", runtimepkg.ErrOutboxClaimActive),
			code:   "OUTBOX_CLAIM_ACTIVE",
			status: http.StatusBadRequest,
		},
		{
			name:   "invalid fee",
			err:    fmt.Errorf("%w: bad", pool.ErrInvalidFee),
			code:   "INVALID_ARGUMENT",
			status: http.StatusBadRequest,
		},
		{
			name:   "no eligible quotas",
			err:    pool.ErrNoEligibleQuotas,
			code:   "FAILED_PRECONDITION",
			status: http.StatusBadRequest,
		},
		{
			name:   "collateral not verified",
			err:    fmt.Errorf("%w: bad", pool.ErrCollateralNotVerified),
			code:   "FAILED_PRECONDITION",
			status: http.StatusBadRequest,
		},
		{
			name:   "policy evaluation failed",
			err:    fmt.Errorf("%w: bad", policy.ErrEvaluationFailed),
			code:   "FAILED_PRECONDITION",
			status: http.StatusBadRequest,
		},
	}
	for _, tc := range restCases {
		t.Run("rest "+tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/fail", nil)
			rec := httptest.NewRecorder()
			api.HTTPErrorHandler(req.Context(), mux, nil, rec, req, api.MapError(tc.err, "req-rest", ""))
			if rec.Code != tc.status {
				t.Fatalf("status = %d, want %d: %s", rec.Code, tc.status, rec.Body.String())
			}
			var body map[string]any
			if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
				t.Fatalf("decode error body: %v", err)
			}
			if body["code"] != tc.code || body["message"] == "" {
				t.Errorf("error body = %+v", body)
			}
		})
	}
}

func TestServerHealthAndGracefulShutdown(t *testing.T) {
	db, _ := openAPITestPool(t)
	ctx := context.Background()
	server, err := api.NewServer(api.Config{
		GRPCAddr:       "127.0.0.1:0",
		HTTPAddr:       "127.0.0.1:0",
		RequestTimeout: 5 * time.Second,
	}, db)
	if err != nil {
		t.Fatalf("new server: %v", err)
	}
	if err := server.Start(); err != nil {
		t.Fatalf("start server: %v", err)
	}
	shutdown := func() {
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := server.Shutdown(shutdownCtx); err != nil {
			t.Errorf("shutdown server: %v", err)
		}
	}
	t.Cleanup(shutdown)

	conn, err := grpc.NewClient(server.GRPCAddr(), grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		t.Fatalf("dial grpc: %v", err)
	}
	defer conn.Close()
	healthResp, err := grpc_health_v1.NewHealthClient(conn).Check(ctx, &grpc_health_v1.HealthCheckRequest{})
	if err != nil {
		t.Fatalf("grpc health check: %v", err)
	}
	if healthResp.Status != grpc_health_v1.HealthCheckResponse_SERVING {
		t.Errorf("grpc health status = %s, want SERVING", healthResp.Status)
	}

	httpResp, err := http.Get("http://" + server.HTTPAddr() + "/healthz")
	if err != nil {
		t.Fatalf("http health check: %v", err)
	}
	defer httpResp.Body.Close()
	body, _ := io.ReadAll(httpResp.Body)
	if httpResp.StatusCode != http.StatusOK || string(body) != `{"status":"ok"}` {
		t.Errorf("http health = %d %q", httpResp.StatusCode, body)
	}

	shutdown()
	shutdownCtx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := server.Shutdown(shutdownCtx); err != nil {
		t.Errorf("second shutdown = %v, want nil", err)
	}
}

func TestServerServesOpenAPIAndDocs(t *testing.T) {
	db, _ := openAPITestPool(t)
	server, _ := startCoreAPIServer(t, db, api.Config{})

	client := &http.Client{Timeout: 5 * time.Second}
	resp, err := client.Get("http://" + server.HTTPAddr() + "/openapi.json")
	if err != nil {
		t.Fatalf("get openapi.json: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("openapi status = %d", resp.StatusCode)
	}
	if got := resp.Header.Get("Content-Type"); got != "application/json" {
		t.Errorf("openapi content-type = %q, want application/json", got)
	}
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read openapi body: %v", err)
	}
	var spec struct {
		Swagger string `json:"swagger"`
		Info    struct {
			Title string `json:"title"`
		} `json:"info"`
		Paths map[string]map[string]any `json:"paths"`
	}
	if err := json.Unmarshal(body, &spec); err != nil {
		t.Fatalf("decode openapi body: %v", err)
	}
	if spec.Swagger != "2.0" || spec.Info.Title != "Tranche API" || len(spec.Paths) == 0 {
		t.Errorf("openapi spec header = %q %+v paths=%d", spec.Swagger, spec.Info, len(spec.Paths))
	}
	if _, ok := spec.Paths["/v1/pools"]["post"]; !ok {
		t.Error("openapi spec has no POST /v1/pools")
	}
	if _, ok := spec.Paths["/v1/pools/{pool_id}/period-closes"]["post"]; !ok {
		t.Error("openapi spec has no POST /v1/pools/{pool_id}/period-closes")
	}

	docsResp, err := client.Get("http://" + server.HTTPAddr() + "/docs")
	if err != nil {
		t.Fatalf("get /docs: %v", err)
	}
	docsBody, _ := io.ReadAll(docsResp.Body)
	_ = docsResp.Body.Close()
	if docsResp.StatusCode != http.StatusOK {
		t.Fatalf("/docs status = %d", docsResp.StatusCode)
	}
	if got := docsResp.Header.Get("Content-Type"); got != "text/html; charset=utf-8" {
		t.Errorf("/docs content-type = %q", got)
	}
	if !strings.Contains(string(docsBody), "SwaggerUIBundle") ||
		!strings.Contains(string(docsBody), `url: "/openapi.json"`) {
		t.Error("/docs body does not load the OpenAPI spec")
	}
}

func readClock(ctx context.Context, tx *database.Tx) (runtimepkg.VirtualClock, error) {
	return runtimepkg.GetVirtualClock(ctx, tx)
}

func errorDetail(t *testing.T, st *status.Status) *commonv1.Error {
	t.Helper()
	for _, detail := range st.Details() {
		if apiErr, ok := detail.(*commonv1.Error); ok {
			return apiErr
		}
	}
	t.Fatalf("status %v has no commonv1.Error detail: %+v", st.Code(), st.Details())
	return nil
}

func openAPITestPool(t *testing.T) (*pgxpool.Pool, *pgxpool.Pool) {
	t.Helper()
	db, adminPool := testutil.OpenTestDB(t, "tranche_api_test_")
	ctx := context.Background()
	if _, err := database.Migrate(ctx, db); err != nil {
		t.Fatalf("run migrations: %v", err)
	}
	return db, adminPool
}
