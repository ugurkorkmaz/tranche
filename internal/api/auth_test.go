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

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"

	_ "github.com/ugurkorkmaz/tranche/gen/go/tranche/collateral/v1"
	_ "github.com/ugurkorkmaz/tranche/gen/go/tranche/ledger/v1"
	_ "github.com/ugurkorkmaz/tranche/gen/go/tranche/liquidity/v1"
	_ "github.com/ugurkorkmaz/tranche/gen/go/tranche/policy/v1"
	poolv1 "github.com/ugurkorkmaz/tranche/gen/go/tranche/pool/v1"
	_ "github.com/ugurkorkmaz/tranche/gen/go/tranche/runtime/v1"
	runtimev1 "github.com/ugurkorkmaz/tranche/gen/go/tranche/runtime/v1"
	"github.com/ugurkorkmaz/tranche/internal/api"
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
		"sub":   "user-1",
		"iss":   testJWTIssuer,
		"aud":   testJWTAudience,
		"exp":   now + 3600,
		"roles": []string{"member", "operator"},
	}
	token := signHS256Token(t, testJWTSecret, "HS256", validClaims)
	identity, err := auth.Authenticate(context.Background(), token)
	if err != nil {
		t.Fatalf("authenticate valid token: %v", err)
	}
	if identity.Subject != "user-1" || identity.HighestRole() != api.RoleOperator ||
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

	invalidCases := []struct {
		name   string
		token  string
		mutate func(map[string]any)
	}{
		{"empty token", "", nil},
		{"malformed token", "not-a-jwt", nil},
		{"wrong signature", signHS256Token(t, "wrong-secret-0123456789abcdef", "HS256", validClaims), nil},
		{"expired", signHS256Token(t, testJWTSecret, "HS256", map[string]any{
			"sub": "u", "iss": testJWTIssuer, "aud": testJWTAudience, "exp": now - 1, "role": "member",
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
			"sub": subject, "iss": testJWTIssuer, "aud": testJWTAudience,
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
