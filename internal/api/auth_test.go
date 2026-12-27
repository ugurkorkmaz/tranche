package api_test

import (
	"context"
	"crypto"
	"crypto/hmac"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"

	"github.com/ugurkorkmaz/tranche/internal/api"
	collateralv1 "github.com/ugurkorkmaz/tranche/internal/contracts/collateral/v1"
	commonv1 "github.com/ugurkorkmaz/tranche/internal/contracts/common/v1"
	_ "github.com/ugurkorkmaz/tranche/internal/contracts/ledger/v1"
	_ "github.com/ugurkorkmaz/tranche/internal/contracts/liquidity/v1"
	_ "github.com/ugurkorkmaz/tranche/internal/contracts/policy/v1"
	poolv1 "github.com/ugurkorkmaz/tranche/internal/contracts/pool/v1"
	_ "github.com/ugurkorkmaz/tranche/internal/contracts/runtime/v1"
	runtimev1 "github.com/ugurkorkmaz/tranche/internal/contracts/runtime/v1"
	"github.com/ugurkorkmaz/tranche/internal/policy"
)

const (
	testJWTSecret   = "0123456789abcdef0123456789abcdef"
	testJWTIssuer   = "https://issuer.example.test"
	testJWTAudience = "tranche-api"
)

func TestAuthConfigFromEnv(t *testing.T) {
	t.Setenv("TRANCHE_DATABASE_URL", "postgres://example/db")
	t.Setenv("TRANCHE_AUTH_MODE", "jwt")
	t.Setenv("TRANCHE_JWT_ISSUER", testJWTIssuer)
	t.Setenv("TRANCHE_JWT_AUDIENCE", testJWTAudience)
	t.Setenv("TRANCHE_JWT_HMAC_SECRET", testJWTSecret)
	t.Setenv("TRANCHE_JWT_PUBLIC_KEY_PEM", "")
	cfg, err := api.ConfigFromEnv()
	if err != nil {
		t.Fatalf("jwt auth config: %v", err)
	}
	if cfg.AuthMode != api.AuthModeJWT || cfg.JWTIssuer != testJWTIssuer ||
		cfg.JWTAudience != testJWTAudience || cfg.JWTHMACSecret != testJWTSecret {
		t.Errorf("jwt config = %+v", cfg)
	}

	t.Setenv("TRANCHE_AUTH_MODE", "magic")
	if _, err := api.ConfigFromEnv(); err == nil {
		t.Error("invalid auth mode error = nil, want error")
	}
	t.Setenv("TRANCHE_AUTH_MODE", "jwt")
	t.Setenv("TRANCHE_JWT_ISSUER", "")
	if _, err := api.ConfigFromEnv(); err == nil {
		t.Error("missing issuer error = nil, want error")
	}
	t.Setenv("TRANCHE_JWT_ISSUER", testJWTIssuer)
	t.Setenv("TRANCHE_JWT_HMAC_SECRET", "")
	t.Setenv("TRANCHE_JWT_PUBLIC_KEY_PEM", "")
	if _, err := api.ConfigFromEnv(); err == nil {
		t.Error("missing key material error = nil, want error")
	}
	t.Setenv("TRANCHE_JWT_HMAC_SECRET", testJWTSecret)
	t.Setenv("TRANCHE_JWT_PUBLIC_KEY_PEM", "pem")
	if _, err := api.ConfigFromEnv(); err == nil {
		t.Error("both key types error = nil, want error")
	}
}

func TestJWTVerifier(t *testing.T) {
	auth, err := api.NewAuthenticator(api.Config{
		AuthMode:      api.AuthModeJWT,
		JWTIssuer:     testJWTIssuer,
		JWTAudience:   testJWTAudience,
		JWTHMACSecret: testJWTSecret,
	})
	if err != nil {
		t.Fatalf("new HMAC authenticator: %v", err)
	}
	now := time.Now().Unix()
	validClaims := map[string]any{
		"sub":            "user-1",
		"participant_id": "11111111-1111-1111-1111-111111111111",
		"iss":            testJWTIssuer,
		"aud":            testJWTAudience,
		"exp":            now + 3600,
		"roles":          []string{"member", "operator"},
	}
	token := signHS256Token(t, testJWTSecret, "HS256", validClaims)
	identity, err := auth.Authenticate(context.Background(), token)
	if err != nil {
		t.Fatalf("authenticate valid token: %v", err)
	}
	if identity.Subject != "user-1" ||
		identity.ParticipantID != "11111111-1111-1111-1111-111111111111" ||
		identity.HighestRole() != api.RoleOperator ||
		!identity.Allows(api.RoleMember) || !identity.Allows(api.RoleOperator) ||
		identity.Allows(api.RoleAdmin) {
		t.Errorf("identity = %+v", identity)
	}

	arrayAud := map[string]any{
		"sub":  "user-2",
		"iss":  testJWTIssuer,
		"aud":  []string{"other", testJWTAudience},
		"exp":  now + 3600,
		"role": "admin",
	}
	identity, err = auth.Authenticate(context.Background(), signHS256Token(t, testJWTSecret, "HS256", arrayAud))
	if err != nil || identity.HighestRole() != api.RoleAdmin {
		t.Fatalf("array audience/single role identity=%+v err=%v", identity, err)
	}

	memberClaims := map[string]any{
		"sub": "user-3", "participant_id": "33333333-3333-3333-3333-333333333333",
		"iss": testJWTIssuer, "aud": testJWTAudience, "exp": now + 3600, "role": "member",
	}
	identity, err = auth.Authenticate(context.Background(), signHS256Token(t, testJWTSecret, "HS256", memberClaims))
	if err != nil || identity.ParticipantID != "33333333-3333-3333-3333-333333333333" {
		t.Fatalf("member identity=%+v err=%v", identity, err)
	}

	invalidCases := []struct {
		name   string
		token  string
		mutate func(map[string]any)
	}{
		{"empty token", "", nil},
		{"malformed token", "not-a-jwt", nil},
		{"wrong signature", signHS256Token(t, "wrong-secret-0123456789abcdef", "HS256", validClaims), nil},
		{"expired", signHS256Token(t, testJWTSecret, "HS256", map[string]any{
			"sub": "u", "participant_id": "11111111-1111-1111-1111-111111111111",
			"iss": testJWTIssuer, "aud": testJWTAudience, "exp": now - 1, "role": "member",
		}), nil},
		{"missing exp", signHS256Token(t, testJWTSecret, "HS256", map[string]any{
			"sub": "u", "iss": testJWTIssuer, "aud": testJWTAudience, "role": "member",
		}), nil},
		{"wrong issuer", signHS256Token(t, testJWTSecret, "HS256", map[string]any{
			"sub": "u", "iss": "other", "aud": testJWTAudience, "exp": now + 60, "role": "member",
		}), nil},
		{"wrong audience", signHS256Token(t, testJWTSecret, "HS256", map[string]any{
			"sub": "u", "iss": testJWTIssuer, "aud": "other", "exp": now + 60, "role": "member",
		}), nil},
		{"missing subject", signHS256Token(t, testJWTSecret, "HS256", map[string]any{
			"iss": testJWTIssuer, "aud": testJWTAudience, "exp": now + 60, "role": "member",
		}), nil},
		{"member missing participant_id", signHS256Token(t, testJWTSecret, "HS256", map[string]any{
			"sub": "u", "iss": testJWTIssuer, "aud": testJWTAudience, "exp": now + 60, "role": "member",
		}), nil},
		{"member invalid participant_id", signHS256Token(t, testJWTSecret, "HS256", map[string]any{
			"sub": "u", "participant_id": "not-a-uuid", "iss": testJWTIssuer, "aud": testJWTAudience,
			"exp": now + 60, "role": "member",
		}), nil},
		{"wrong algorithm", signHS256Token(t, testJWTSecret, "RS256", validClaims), nil},
	}
	for _, tc := range invalidCases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := auth.Authenticate(context.Background(), tc.token); !errors.Is(err, api.ErrUnauthenticated) {
				t.Fatalf("authenticate error = %v, want ErrUnauthenticated", err)
			}
		})
	}

	privateKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("generate RSA key: %v", err)
	}
	der, err := x509.MarshalPKIXPublicKey(&privateKey.PublicKey)
	if err != nil {
		t.Fatalf("marshal RSA public key: %v", err)
	}
	pemBytes := pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der})
	rsaAuth, err := api.NewAuthenticator(api.Config{
		AuthMode:        api.AuthModeJWT,
		JWTIssuer:       testJWTIssuer,
		JWTAudience:     testJWTAudience,
		JWTRSAPublicKey: string(pemBytes),
	})
	if err != nil {
		t.Fatalf("new RSA authenticator: %v", err)
	}
	rsaToken := signRS256Token(t, privateKey, validClaims)
	identity, err = rsaAuth.Authenticate(context.Background(), rsaToken)
	if err != nil || identity.Subject != "user-1" {
		t.Fatalf("authenticate RSA token identity=%+v err=%v", identity, err)
	}
	if _, err := rsaAuth.Authenticate(context.Background(), signHS256Token(t, testJWTSecret, "HS256", validClaims)); !errors.Is(err, api.ErrUnauthenticated) {
		t.Fatalf("HS256 token rejected by RSA authenticator error = %v", err)
	}

	if disabled, err := api.NewAuthenticator(api.Config{AuthMode: api.AuthModeDisabled}); err != nil || disabled != nil {
		t.Errorf("disabled authenticator = %v err=%v, want nil/nil", disabled, err)
	}
	if _, err := api.NewAuthenticator(api.Config{AuthMode: "magic"}); err == nil {
		t.Error("unsupported auth mode error = nil, want error")
	}
	if _, err := api.NewAuthenticator(api.Config{
		AuthMode: api.AuthModeJWT, JWTIssuer: testJWTIssuer, JWTAudience: testJWTAudience, JWTHMACSecret: "short",
	}); err == nil {
		t.Error("short HMAC secret error = nil, want error")
	}
	if _, err := api.NewAuthenticator(api.Config{
		AuthMode: api.AuthModeJWT, JWTIssuer: testJWTIssuer, JWTAudience: testJWTAudience, JWTRSAPublicKey: "not-a-pem",
	}); err == nil {
		t.Error("invalid PEM error = nil, want error")
	}
}

func TestMethodPermissionsCoverAllProtoMethods(t *testing.T) {
	count := 0
	protoregistry.GlobalFiles.RangeFiles(func(file protoreflect.FileDescriptor) bool {
		if !strings.HasPrefix(string(file.Package()), "tranche.") {
			return true
		}
		services := file.Services()
		for i := 0; i < services.Len(); i++ {
			service := services.Get(i)
			methods := service.Methods()
			for j := 0; j < methods.Len(); j++ {
				fullMethod := "/" + string(service.FullName()) + "/" + string(methods.Get(j).Name())
				role, ok := api.RequiredRoleForMethod(fullMethod)
				if !ok {
					t.Errorf("proto method %s has no role permission", fullMethod)
					continue
				}
				if role != api.RoleMember && role != api.RoleOperator && role != api.RoleAdmin {
					t.Errorf("proto method %s role = %q", fullMethod, role)
				}
				count++
			}
		}
		return true
	})
	if count == 0 {
		t.Fatal("no proto methods found")
	}
}

func TestAuthorizeMethod(t *testing.T) {
	member := api.Identity{Subject: "m", Roles: []api.Role{api.RoleMember}}
	operator := api.Identity{Subject: "o", Roles: []api.Role{api.RoleOperator}}
	admin := api.Identity{Subject: "a", Roles: []api.Role{api.RoleAdmin}}
	empty := api.Identity{Subject: "none"}
	poolGet := "/tranche.pool.v1.PoolService/GetPool"
	poolCreate := "/tranche.pool.v1.PoolService/CreatePool"
	policyActivate := "/tranche.policy.v1.PolicyService/ActivatePolicyVersion"
	policySetBinding := "/tranche.policy.v1.PolicyService/SetPolicyBinding"
	policyGetBinding := "/tranche.policy.v1.PolicyService/GetPolicyBinding"
	policyListBindings := "/tranche.policy.v1.PolicyService/ListPolicyBindings"
	advanceClock := "/tranche.runtime.v1.RuntimeService/AdvanceVirtualClock"

	if err := api.AuthorizeMethod(member, poolGet, false); err != nil {
		t.Errorf("member GetPool error = %v", err)
	}
	if err := api.AuthorizeMethod(member, poolCreate, false); !errors.Is(err, api.ErrPermissionDenied) {
		t.Errorf("member CreatePool error = %v, want ErrPermissionDenied", err)
	}
	if err := api.AuthorizeMethod(operator, poolCreate, false); err != nil {
		t.Errorf("operator CreatePool error = %v", err)
	}
	if err := api.AuthorizeMethod(operator, policyActivate, false); !errors.Is(err, api.ErrPermissionDenied) {
		t.Errorf("operator ActivatePolicyVersion error = %v, want ErrPermissionDenied", err)
	}
	if err := api.AuthorizeMethod(admin, policyActivate, false); err != nil {
		t.Errorf("admin ActivatePolicyVersion error = %v", err)
	}
	if err := api.AuthorizeMethod(operator, policySetBinding, false); !errors.Is(err, api.ErrPermissionDenied) {
		t.Errorf("operator SetPolicyBinding error = %v, want ErrPermissionDenied", err)
	}
	if err := api.AuthorizeMethod(admin, policySetBinding, false); err != nil {
		t.Errorf("admin SetPolicyBinding error = %v", err)
	}
	if err := api.AuthorizeMethod(operator, policyGetBinding, false); err != nil {
		t.Errorf("operator GetPolicyBinding error = %v", err)
	}
	if err := api.AuthorizeMethod(operator, policyListBindings, false); err != nil {
		t.Errorf("operator ListPolicyBindings error = %v", err)
	}
	if err := api.AuthorizeMethod(admin, "/unknown/Method", false); !errors.Is(err, api.ErrPermissionDenied) {
		t.Errorf("unknown method error = %v, want ErrPermissionDenied", err)
	}
	if err := api.AuthorizeMethod(empty, poolGet, false); !errors.Is(err, api.ErrPermissionDenied) {
		t.Errorf("roleless GetPool error = %v, want ErrPermissionDenied", err)
	}
	if err := api.AuthorizeMethod(operator, advanceClock, false); !errors.Is(err, api.ErrDemoDisabled) {
		t.Errorf("demo disabled advance clock error = %v, want ErrDemoDisabled", err)
	}
	if err := api.AuthorizeMethod(admin, advanceClock, false); !errors.Is(err, api.ErrDemoDisabled) {
		t.Errorf("admin demo disabled error = %v, want ErrDemoDisabled", err)
	}
	for _, method := range []string{
		"/tranche.runtime.v1.RuntimeService/CreateSimRun",
		"/tranche.runtime.v1.RuntimeService/StartSimRun",
		"/tranche.runtime.v1.RuntimeService/FinishSimRun",
		"/tranche.runtime.v1.RuntimeService/GetSimRun",
		"/tranche.runtime.v1.RuntimeService/RunCampaignStudio",
	} {
		if err := api.AuthorizeMethod(operator, method, false); !errors.Is(err, api.ErrDemoDisabled) {
			t.Errorf("demo disabled %s error = %v, want ErrDemoDisabled", method, err)
		}
	}
	if err := api.AuthorizeMethod(operator, advanceClock, true); err != nil {
		t.Errorf("demo enabled advance clock error = %v", err)
	}
	if err := api.AuthorizeMethod(member, advanceClock, true); !errors.Is(err, api.ErrPermissionDenied) {
		t.Errorf("member demo advance clock error = %v, want ErrPermissionDenied", err)
	}
}

func TestAuthInterceptor(t *testing.T) {
	db, _ := openAPITestPool(t)
	auth, err := api.NewAuthenticator(api.Config{
		AuthMode:      api.AuthModeJWT,
		JWTIssuer:     testJWTIssuer,
		JWTAudience:   testJWTAudience,
		JWTHMACSecret: testJWTSecret,
	})
	if err != nil {
		t.Fatalf("new authenticator: %v", err)
	}
	interceptor := api.NewUnaryInterceptor(api.InterceptorConfig{
		DB:       db,
		Timeout:  5 * time.Second,
		Auth:     auth,
		DemoMode: false,
	})
	now := time.Now().Unix()
	tokenFor := func(subject, role string) string {
		return signHS256Token(t, testJWTSecret, "HS256", map[string]any{
			"sub": subject, "participant_id": "11111111-1111-1111-1111-111111111111",
			"iss": testJWTIssuer, "aud": testJWTAudience,
			"exp": now + 3600, "role": role,
		})
	}
	withToken := func(ctx context.Context, token string) context.Context {
		return metadata.NewIncomingContext(ctx, metadata.Pairs("authorization", "Bearer "+token))
	}
	ctx := context.Background()

	t.Run("missing token unauthenticated", func(t *testing.T) {
		_, err := interceptor(ctx, &poolv1.GetPoolRequest{}, &grpc.UnaryServerInfo{
			FullMethod: "/tranche.pool.v1.PoolService/GetPool",
		}, func(context.Context, any) (any, error) {
			t.Error("handler called without token")
			return nil, nil
		})
		st, _ := status.FromError(err)
		if st.Code() != codes.Unauthenticated {
			t.Fatalf("status = %s, want Unauthenticated", st.Code())
		}
		detail := errorDetail(t, st)
		if detail.Code != "UNAUTHENTICATED" {
			t.Errorf("detail = %+v", detail)
		}
	})

	t.Run("invalid token unauthenticated", func(t *testing.T) {
		_, err := interceptor(withToken(ctx, "bad"), &poolv1.GetPoolRequest{}, &grpc.UnaryServerInfo{
			FullMethod: "/tranche.pool.v1.PoolService/GetPool",
		}, func(context.Context, any) (any, error) {
			t.Error("handler called with invalid token")
			return nil, nil
		})
		if st, _ := status.FromError(err); st.Code() != codes.Unauthenticated {
			t.Fatalf("status = %s, want Unauthenticated", st.Code())
		}
	})

	t.Run("member read allowed and identity in context", func(t *testing.T) {
		_, err := interceptor(withToken(ctx, tokenFor("member-1", "member")), &poolv1.GetPoolRequest{}, &grpc.UnaryServerInfo{
			FullMethod: "/tranche.pool.v1.PoolService/GetPool",
		}, func(ctx context.Context, _ any) (any, error) {
			identity, ok := api.IdentityFromContext(ctx)
			if !ok || identity.Subject != "member-1" || identity.HighestRole() != api.RoleMember {
				t.Errorf("identity in context = %+v ok=%v", identity, ok)
			}
			return "member-ok", nil
		})
		if err != nil {
			t.Fatalf("member read: %v", err)
		}
	})

	t.Run("member mutation denied", func(t *testing.T) {
		called := false
		_, err := interceptor(withToken(ctx, tokenFor("member-1", "member")), &poolv1.CreatePoolRequest{
			IdempotencyKey: "key-1",
		}, &grpc.UnaryServerInfo{
			FullMethod: "/tranche.pool.v1.PoolService/CreatePool",
		}, func(context.Context, any) (any, error) {
			called = true
			return nil, nil
		})
		if called {
			t.Error("handler called for unauthorized member")
		}
		st, _ := status.FromError(err)
		if st.Code() != codes.PermissionDenied {
			t.Fatalf("status = %s, want PermissionDenied", st.Code())
		}
		detail := errorDetail(t, st)
		if detail.Code != "PERMISSION_DENIED" || detail.IdempotencyKey != "key-1" {
			t.Errorf("detail = %+v", detail)
		}
	})

	t.Run("operator demo endpoint disabled", func(t *testing.T) {
		_, err := interceptor(withToken(ctx, tokenFor("ops-1", "operator")), &runtimev1.AdvanceVirtualClockRequest{
			IdempotencyKey: "clock-1",
		}, &grpc.UnaryServerInfo{
			FullMethod: "/tranche.runtime.v1.RuntimeService/AdvanceVirtualClock",
		}, func(context.Context, any) (any, error) {
			t.Error("handler called while demo disabled")
			return nil, nil
		})
		st, _ := status.FromError(err)
		if st.Code() != codes.PermissionDenied {
			t.Fatalf("status = %s, want PermissionDenied", st.Code())
		}
		detail := errorDetail(t, st)
		if detail.Code != "DEMO_MODE_DISABLED" || detail.IdempotencyKey != "clock-1" {
			t.Errorf("detail = %+v", detail)
		}
	})

	t.Run("operator demo endpoint enabled", func(t *testing.T) {
		demoInterceptor := api.NewUnaryInterceptor(api.InterceptorConfig{
			DB: db, Timeout: 5 * time.Second, Auth: auth, DemoMode: true,
		})
		_, err := demoInterceptor(withToken(ctx, tokenFor("ops-1", "operator")), &runtimev1.AdvanceVirtualClockRequest{
			IdempotencyKey: "clock-2",
		}, &grpc.UnaryServerInfo{
			FullMethod: "/tranche.runtime.v1.RuntimeService/AdvanceVirtualClock",
		}, func(ctx context.Context, _ any) (any, error) {
			if _, ok := api.TxFromContext(ctx); !ok {
				t.Error("transaction missing in authorized handler")
			}
			if identity, ok := api.IdentityFromContext(ctx); !ok || identity.HighestRole() != api.RoleOperator {
				t.Errorf("identity = %+v ok=%v", identity, ok)
			}
			return "clock-ok", nil
		})
		if err != nil {
			t.Fatalf("demo enabled call: %v", err)
		}
	})

	t.Run("member missing participant_id rejected", func(t *testing.T) {
		called := false
		_, err := interceptor(withToken(ctx, signHS256Token(t, testJWTSecret, "HS256", map[string]any{
			"sub": "member-1", "iss": testJWTIssuer, "aud": testJWTAudience,
			"exp": now + 3600, "role": "member",
		})), &poolv1.GetPoolRequest{}, &grpc.UnaryServerInfo{
			FullMethod: "/tranche.pool.v1.PoolService/GetPool",
		}, func(context.Context, any) (any, error) {
			called = true
			return nil, nil
		})
		if called {
			t.Error("handler called with member token missing participant_id")
		}
		if st, _ := status.FromError(err); st.Code() != codes.Unauthenticated {
			t.Fatalf("status = %s, want Unauthenticated", st.Code())
		}
	})

	t.Run("member invalid participant_id rejected", func(t *testing.T) {
		called := false
		_, err := interceptor(withToken(ctx, signHS256Token(t, testJWTSecret, "HS256", map[string]any{
			"sub": "member-1", "participant_id": "not-a-uuid", "iss": testJWTIssuer,
			"aud": testJWTAudience, "exp": now + 3600, "role": "member",
		})), &poolv1.GetPoolRequest{}, &grpc.UnaryServerInfo{
			FullMethod: "/tranche.pool.v1.PoolService/GetPool",
		}, func(context.Context, any) (any, error) {
			called = true
			return nil, nil
		})
		if called {
			t.Error("handler called with invalid participant_id claim")
		}
		if st, _ := status.FromError(err); st.Code() != codes.Unauthenticated {
			t.Fatalf("status = %s, want Unauthenticated", st.Code())
		}
	})

	t.Run("nil auth demo endpoint disabled", func(t *testing.T) {
		noAuthInterceptor := api.NewUnaryInterceptor(api.InterceptorConfig{
			DB: db, Timeout: 5 * time.Second, Auth: nil, DemoMode: false,
		})
		called := false
		_, err := noAuthInterceptor(ctx, &runtimev1.AdvanceVirtualClockRequest{
			IdempotencyKey: "clock-3",
		}, &grpc.UnaryServerInfo{
			FullMethod: "/tranche.runtime.v1.RuntimeService/AdvanceVirtualClock",
		}, func(context.Context, any) (any, error) {
			called = true
			return nil, nil
		})
		if called {
			t.Error("handler called while demo disabled with nil auth")
		}
		st, _ := status.FromError(err)
		if st.Code() != codes.PermissionDenied {
			t.Fatalf("status = %s, want PermissionDenied", st.Code())
		}
		detail := errorDetail(t, st)
		if detail.Code != "DEMO_MODE_DISABLED" || detail.IdempotencyKey != "clock-3" {
			t.Errorf("detail = %+v", detail)
		}
	})

	t.Run("nil auth demo endpoint enabled", func(t *testing.T) {
		noAuthDemoInterceptor := api.NewUnaryInterceptor(api.InterceptorConfig{
			DB: db, Timeout: 5 * time.Second, Auth: nil, DemoMode: true,
		})
		_, err := noAuthDemoInterceptor(ctx, &runtimev1.AdvanceVirtualClockRequest{
			IdempotencyKey: "clock-4",
		}, &grpc.UnaryServerInfo{
			FullMethod: "/tranche.runtime.v1.RuntimeService/AdvanceVirtualClock",
		}, func(context.Context, any) (any, error) {
			return "clock-ok", nil
		})
		if err != nil {
			t.Fatalf("nil auth demo enabled call: %v", err)
		}
	})

	t.Run("nil auth non-demo method allowed", func(t *testing.T) {
		noAuthInterceptor := api.NewUnaryInterceptor(api.InterceptorConfig{
			DB: db, Timeout: 5 * time.Second, Auth: nil, DemoMode: false,
		})
		_, err := noAuthInterceptor(ctx, &poolv1.GetPoolRequest{}, &grpc.UnaryServerInfo{
			FullMethod: "/tranche.pool.v1.PoolService/GetPool",
		}, func(context.Context, any) (any, error) {
			return "pool-ok", nil
		})
		if err != nil {
			t.Fatalf("nil auth non-demo call: %v", err)
		}
	})
}

func TestInterceptorDemoGateWithoutAuth(t *testing.T) {
	pool, err := pgxpool.New(context.Background(), "postgres://user:pass@127.0.0.1:1/tranche_test?sslmode=disable")
	if err != nil {
		t.Fatalf("new pool: %v", err)
	}
	t.Cleanup(pool.Close)
	interceptor := api.NewUnaryInterceptor(api.InterceptorConfig{
		DB: pool, Timeout: 5 * time.Second, Auth: nil, DemoMode: false,
	})
	for _, method := range []string{
		"/tranche.runtime.v1.RuntimeService/AdvanceVirtualClock",
		"/tranche.runtime.v1.RuntimeService/CreateSimRun",
		"/tranche.runtime.v1.RuntimeService/StartSimRun",
		"/tranche.runtime.v1.RuntimeService/FinishSimRun",
		"/tranche.runtime.v1.RuntimeService/GetSimRun",
		"/tranche.runtime.v1.RuntimeService/RunCampaignStudio",
	} {
		called := false
		_, err := interceptor(context.Background(), &runtimev1.AdvanceVirtualClockRequest{
			IdempotencyKey: "demo-key",
		}, &grpc.UnaryServerInfo{FullMethod: method}, func(context.Context, any) (any, error) {
			called = true
			return nil, nil
		})
		if called {
			t.Errorf("handler called for %s with nil auth and demo disabled", method)
		}
		st, _ := status.FromError(err)
		if st.Code() != codes.PermissionDenied {
			t.Errorf("%s status = %s, want PermissionDenied", method, st.Code())
		}
		if detail := errorDetail(t, st); detail.Code != "DEMO_MODE_DISABLED" {
			t.Errorf("%s detail = %+v", method, detail)
		}
	}
}

func TestQuotaOwnershipAuthorization(t *testing.T) {
	db, _ := openAPITestPool(t)
	_, conn := startCoreAPIServer(t, db, api.Config{
		AuthMode:      api.AuthModeJWT,
		JWTIssuer:     testJWTIssuer,
		JWTAudience:   testJWTAudience,
		JWTHMACSecret: testJWTSecret,
		DemoMode:      true,
	})
	ctx := context.Background()
	now := time.Now().Unix()
	const (
		participantA = "11111111-1111-1111-1111-111111111111"
		participantB = "22222222-2222-2222-2222-222222222222"
		participantC = "33333333-3333-3333-3333-333333333333"
	)
	tokenFor := func(role, participantID string) string {
		claims := map[string]any{
			"sub": role + "-user", "iss": testJWTIssuer, "aud": testJWTAudience,
			"exp": now + 3600, "role": role,
		}
		if participantID != "" {
			claims["participant_id"] = participantID
		}
		return signHS256Token(t, testJWTSecret, "HS256", claims)
	}
	authCtx := func(token string) context.Context {
		return metadata.AppendToOutgoingContext(ctx, "authorization", "Bearer "+token)
	}
	operatorCtx := authCtx(tokenFor("operator", ""))
	adminCtx := authCtx(tokenFor("admin", ""))
	memberACtx := authCtx(tokenFor("member", participantA))
	memberBCtx := authCtx(tokenFor("member", participantB))

	poolClient := poolv1.NewPoolServiceClient(conn)
	collateralClient := collateralv1.NewCollateralServiceClient(conn)

	createdPool, err := poolClient.CreatePool(operatorCtx, &poolv1.CreatePoolRequest{
		IdempotencyKey:   "own-pool-1",
		Code:             "OWN-POOL-1",
		Name:             "Ownership Pool",
		Currency:         &commonv1.CurrencySpec{Currency: "TRY", Scale: 2},
		DeliveryStrategy: poolv1.DeliveryStrategy_DELIVERY_STRATEGY_SEQUENTIAL,
		PolicyVersion:    "v1",
		StartsOn:         "2030-01-31",
	})
	if err != nil {
		t.Fatalf("create pool: %v", err)
	}
	poolID := createdPool.Pool.Id
	if _, err := poolClient.ActivatePool(operatorCtx, &poolv1.ActivatePoolRequest{
		PoolId: poolID, IdempotencyKey: "own-pool-activate",
	}); err != nil {
		t.Fatalf("activate pool: %v", err)
	}
	bindTestPoolPolicy(t, adminCtx, conn, poolID,
		policy.OperationAllocation, policy.OperationRevision, policy.OperationTransfer)
	createQuota := func(key, no, participant string) string {
		t.Helper()
		created, err := poolClient.CreateQuota(operatorCtx, &poolv1.CreateQuotaRequest{
			PoolId: poolID, IdempotencyKey: key, QuotaNo: no,
			ParticipantId:     participant,
			TargetAmount:      &commonv1.Money{Currency: "TRY", Scale: 2, Amount: 12000},
			InstallmentAmount: &commonv1.Money{Currency: "TRY", Scale: 2, Amount: 1000},
			InstallmentCount:  12, TargetPeriod: 2,
			DeliveryStrategy: poolv1.DeliveryStrategy_DELIVERY_STRATEGY_SEQUENTIAL,
			PolicyVersion:    "v1",
		})
		if err != nil {
			t.Fatalf("create quota %s: %v", no, err)
		}
		if _, err := poolClient.TransitionQuotaState(operatorCtx, &poolv1.TransitionQuotaStateRequest{
			QuotaId: created.Quota.Id, IdempotencyKey: key + "-active",
			TargetState: poolv1.QuotaState_QUOTA_STATE_ACTIVE,
		}); err != nil {
			t.Fatalf("activate quota %s: %v", no, err)
		}
		return created.Quota.Id
	}
	quotaA1 := createQuota("own-quota-a1", "OWN-Q-A1", participantA)
	quotaA2 := createQuota("own-quota-a2", "OWN-Q-A2", participantA)
	quotaB1 := createQuota("own-quota-b1", "OWN-Q-B1", participantB)

	createCollateral := func(key, quotaID, participant string) string {
		t.Helper()
		created, err := collateralClient.CreateCollateral(operatorCtx, &collateralv1.CreateCollateralRequest{
			IdempotencyKey: key, QuotaId: quotaID, ParticipantId: participant,
			CollateralType: "PROPERTY",
			AppraisedValue: &commonv1.Money{Currency: "TRY", Scale: 2, Amount: 15000},
			PolicyVersion:  "v1",
		})
		if err != nil {
			t.Fatalf("create collateral %s: %v", key, err)
		}
		return created.Collateral.Id
	}
	collateralA := createCollateral("own-collateral-a", quotaA1, participantA)
	_ = createCollateral("own-collateral-b", quotaB1, participantB)

	t.Run("own and other quota reads", func(t *testing.T) {
		if _, err := poolClient.GetQuota(memberACtx, &poolv1.GetQuotaRequest{QuotaId: quotaA1}); err != nil {
			t.Fatalf("member own GetQuota: %v", err)
		}
		requireGRPCDetail(t, func() error {
			_, err := poolClient.GetQuota(memberBCtx, &poolv1.GetQuotaRequest{QuotaId: quotaA1})
			return err
		}(), codes.PermissionDenied, "PERMISSION_DENIED")
		if _, err := poolClient.GetQuota(operatorCtx, &poolv1.GetQuotaRequest{QuotaId: quotaA1}); err != nil {
			t.Fatalf("operator cross GetQuota: %v", err)
		}
		if _, err := poolClient.GetQuota(adminCtx, &poolv1.GetQuotaRequest{QuotaId: quotaA1}); err != nil {
			t.Fatalf("admin cross GetQuota: %v", err)
		}
		if _, err := poolClient.ListSchedules(memberACtx, &poolv1.ListSchedulesRequest{QuotaId: quotaA1}); err != nil {
			t.Fatalf("member own ListSchedules: %v", err)
		}
		requireGRPCDetail(t, func() error {
			_, err := poolClient.ListSchedules(memberBCtx, &poolv1.ListSchedulesRequest{QuotaId: quotaA1})
			return err
		}(), codes.PermissionDenied, "PERMISSION_DENIED")
	})

	t.Run("quota list is scoped to member participant", func(t *testing.T) {
		ownList, err := poolClient.ListQuotas(memberACtx, &poolv1.ListQuotasRequest{})
		if err != nil || len(ownList.Quotas) != 2 {
			t.Fatalf("member A ListQuotas len=%d err=%v", len(ownList.Quotas), err)
		}
		for _, q := range ownList.Quotas {
			if q.ParticipantId != participantA {
				t.Fatalf("member A saw quota %+v", q)
			}
		}
		otherList, err := poolClient.ListQuotas(memberBCtx, &poolv1.ListQuotasRequest{})
		if err != nil || len(otherList.Quotas) != 1 || otherList.Quotas[0].ParticipantId != participantB {
			t.Fatalf("member B ListQuotas = %+v err=%v", otherList, err)
		}
		requireGRPCDetail(t, func() error {
			_, err := poolClient.ListQuotas(memberACtx, &poolv1.ListQuotasRequest{ParticipantId: participantB})
			return err
		}(), codes.PermissionDenied, "PERMISSION_DENIED")
		if _, err := poolClient.ListQuotas(operatorCtx, &poolv1.ListQuotasRequest{ParticipantId: participantB}); err != nil {
			t.Fatalf("operator cross ListQuotas: %v", err)
		}
	})

	t.Run("collateral reads enforce quota owner", func(t *testing.T) {
		if _, err := collateralClient.GetCollateral(memberACtx, &collateralv1.GetCollateralRequest{CollateralId: collateralA}); err != nil {
			t.Fatalf("member own GetCollateral: %v", err)
		}
		requireGRPCDetail(t, func() error {
			_, err := collateralClient.GetCollateral(memberBCtx, &collateralv1.GetCollateralRequest{CollateralId: collateralA})
			return err
		}(), codes.PermissionDenied, "PERMISSION_DENIED")
		requireGRPCDetail(t, func() error {
			_, err := collateralClient.ListLiens(memberBCtx, &collateralv1.ListLiensRequest{CollateralId: collateralA})
			return err
		}(), codes.PermissionDenied, "PERMISSION_DENIED")
		if _, err := collateralClient.ListLiens(memberACtx, &collateralv1.ListLiensRequest{CollateralId: collateralA}); err != nil {
			t.Fatalf("member own ListLiens: %v", err)
		}
		requireGRPCDetail(t, func() error {
			_, err := collateralClient.ListCollaterals(memberBCtx, &collateralv1.ListCollateralsRequest{QuotaId: quotaA1})
			return err
		}(), codes.PermissionDenied, "PERMISSION_DENIED")
		list, err := collateralClient.ListCollaterals(memberACtx, &collateralv1.ListCollateralsRequest{})
		if err != nil || len(list.Collaterals) != 1 || list.Collaterals[0].Id != collateralA {
			t.Fatalf("member A ListCollaterals = %+v err=%v", list, err)
		}
	})

	t.Run("member mutations require source quota ownership", func(t *testing.T) {
		requireGRPCDetail(t, func() error {
			_, err := poolClient.TransferQuota(memberBCtx, &poolv1.TransferQuotaRequest{
				QuotaId: quotaA1, IdempotencyKey: "own-transfer-b-denied",
				ToParticipantId: participantC,
				TransferFee:     &commonv1.Money{Currency: "TRY", Scale: 2, Amount: 0},
				FeePayer:        poolv1.TransferFeePayer_TRANSFER_FEE_PAYER_NONE,
				PolicyVersion:   "v1",
			})
			return err
		}(), codes.PermissionDenied, "PERMISSION_DENIED")
		requireGRPCDetail(t, func() error {
			_, err := poolClient.RequestExit(memberBCtx, &poolv1.RequestExitRequest{
				QuotaId: quotaA1, IdempotencyKey: "own-exit-b-denied",
				SettlementMode:   poolv1.SettlementMode_SETTLEMENT_MODE_LUMP_SUM,
				PrincipalBase:    &commonv1.Money{Currency: "TRY", Scale: 2, Amount: 5000},
				WithheldAmount:   &commonv1.Money{Currency: "TRY", Scale: 2, Amount: 0},
				SettlementAmount: &commonv1.Money{Currency: "TRY", Scale: 2, Amount: 5000},
				PolicyVersion:    "v1",
			})
			return err
		}(), codes.PermissionDenied, "PERMISSION_DENIED")

		transferred, err := poolClient.TransferQuota(memberACtx, &poolv1.TransferQuotaRequest{
			QuotaId: quotaA2, IdempotencyKey: "own-transfer-a-allowed",
			ToParticipantId: participantC,
			TransferFee:     &commonv1.Money{Currency: "TRY", Scale: 2, Amount: 0},
			FeePayer:        poolv1.TransferFeePayer_TRANSFER_FEE_PAYER_NONE,
			PolicyVersion:   "v1",
		})
		if err != nil {
			t.Fatalf("member own TransferQuota: %v", err)
		}
		if transferred.Quota.ParticipantId != participantC {
			t.Fatalf("transferred quota participant = %s", transferred.Quota.ParticipantId)
		}
		requireGRPCDetail(t, func() error {
			_, err := poolClient.GetQuota(memberACtx, &poolv1.GetQuotaRequest{QuotaId: quotaA2})
			return err
		}(), codes.PermissionDenied, "PERMISSION_DENIED")
		operatorTransfer, err := poolClient.TransferQuota(operatorCtx, &poolv1.TransferQuotaRequest{
			QuotaId: quotaA1, IdempotencyKey: "own-transfer-operator-allowed",
			ToParticipantId: participantC,
			TransferFee:     &commonv1.Money{Currency: "TRY", Scale: 2, Amount: 0},
			FeePayer:        poolv1.TransferFeePayer_TRANSFER_FEE_PAYER_NONE,
			PolicyVersion:   "v1",
		})
		if err != nil || operatorTransfer.Quota.ParticipantId != participantC {
			t.Fatalf("operator cross TransferQuota = %+v err=%v", operatorTransfer, err)
		}
	})
}

func TestAuthErrorMapping(t *testing.T) {
	cases := []struct {
		err       error
		code      codes.Code
		errorCode string
	}{
		{api.ErrUnauthenticated, codes.Unauthenticated, "UNAUTHENTICATED"},
		{api.ErrPermissionDenied, codes.PermissionDenied, "PERMISSION_DENIED"},
		{api.ErrDemoDisabled, codes.PermissionDenied, "DEMO_MODE_DISABLED"},
	}
	for _, tc := range cases {
		st, _ := status.FromError(api.MapError(tc.err, "req", ""))
		if st.Code() != tc.code {
			t.Errorf("%s code = %s, want %s", tc.errorCode, st.Code(), tc.code)
		}
		if detail := errorDetail(t, st); detail.Code != tc.errorCode {
			t.Errorf("detail code = %s, want %s", detail.Code, tc.errorCode)
		}
	}
}

func signHS256Token(t *testing.T, secret, alg string, claims map[string]any) string {
	t.Helper()
	headerBytes, err := json.Marshal(map[string]any{"alg": alg, "typ": "JWT"})
	if err != nil {
		t.Fatal(err)
	}
	claimsBytes, err := json.Marshal(claims)
	if err != nil {
		t.Fatal(err)
	}
	signingInput := base64.RawURLEncoding.EncodeToString(headerBytes) + "." +
		base64.RawURLEncoding.EncodeToString(claimsBytes)
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write([]byte(signingInput))
	return signingInput + "." + base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

func signRS256Token(t *testing.T, key *rsa.PrivateKey, claims map[string]any) string {
	t.Helper()
	headerBytes, err := json.Marshal(map[string]any{"alg": "RS256", "typ": "JWT"})
	if err != nil {
		t.Fatal(err)
	}
	claimsBytes, err := json.Marshal(claims)
	if err != nil {
		t.Fatal(err)
	}
	signingInput := base64.RawURLEncoding.EncodeToString(headerBytes) + "." +
		base64.RawURLEncoding.EncodeToString(claimsBytes)
	digest := sha256.Sum256([]byte(signingInput))
	signature, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, digest[:])
	if err != nil {
		t.Fatal(err)
	}
	return signingInput + "." + base64.RawURLEncoding.EncodeToString(signature)
}
