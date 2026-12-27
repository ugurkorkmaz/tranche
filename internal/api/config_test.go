package api_test

import (
	"context"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ugurkorkmaz/tranche/internal/api"
)

func openDummyAPIPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	pool, err := pgxpool.New(context.Background(), "postgres://postgres:postgres@127.0.0.1:1/tranche")
	if err != nil {
		t.Fatalf("create dummy pool: %v", err)
	}
	t.Cleanup(pool.Close)
	return pool
}

func TestNewServerEnforcesAuthDisabledLoopback(t *testing.T) {
	db := openDummyAPIPool(t)

	t.Run("rejects wildcard and non-loopback when auth is nil", func(t *testing.T) {
		for _, tc := range []struct{ name, grpc, http string }{
			{"empty grpc host", ":50051", "127.0.0.1:0"},
			{"wildcard http", "127.0.0.1:0", "0.0.0.0:8080"},
			{"ipv6 wildcard", "[::]:50051", "127.0.0.1:0"},
			{"external grpc", "192.168.1.10:50051", "127.0.0.1:0"},
		} {
			t.Run(tc.name, func(t *testing.T) {
				_, err := api.NewServer(api.Config{
					GRPCAddr: tc.grpc,
					HTTPAddr: tc.http,
				}, db)
				if err == nil || !strings.Contains(err.Error(), "loopback") {
					t.Errorf("NewServer err = %v; want loopback validation error", err)
				}
			})
		}
	})

	t.Run("accepts loopback with auth disabled", func(t *testing.T) {
		for _, mode := range []string{"", api.AuthModeDisabled} {
			_, err := api.NewServer(api.Config{
				GRPCAddr: "127.0.0.1:0",
				HTTPAddr: "localhost:0",
				AuthMode: mode,
			}, db)
			if err != nil {
				t.Errorf("NewServer auth mode %q err = %v; want nil", mode, err)
			}
		}
	})

	t.Run("accepts external address with jwt auth", func(t *testing.T) {
		_, err := api.NewServer(api.Config{
			GRPCAddr:      "0.0.0.0:50051",
			HTTPAddr:      ":8080",
			AuthMode:      api.AuthModeJWT,
			JWTIssuer:     "https://issuer.example.com",
			JWTAudience:   "tranche",
			JWTHMACSecret: "0123456789abcdef0123456789abcdef",
		}, db)
		if err != nil {
			t.Fatalf("NewServer jwt external err = %v; want nil", err)
		}
	})
}

func TestAuthDisabledRequiresLoopbackListeners(t *testing.T) {
	baseEnv := func(t *testing.T) {
		t.Helper()
		t.Setenv("TRANCHE_DATABASE_URL", "postgres://user:pass@localhost:5432/tranche")
		t.Setenv("TRANCHE_GRPC_ADDR", "")
		t.Setenv("TRANCHE_HTTP_ADDR", "")
		t.Setenv("TRANCHE_AUTH_MODE", "")
		t.Setenv("TRANCHE_JWT_ISSUER", "")
		t.Setenv("TRANCHE_JWT_AUDIENCE", "")
		t.Setenv("TRANCHE_JWT_HMAC_SECRET", "")
		t.Setenv("TRANCHE_JWT_PUBLIC_KEY_PEM", "")
	}

	t.Run("defaults to loopback", func(t *testing.T) {
		baseEnv(t)
		cfg, err := api.ConfigFromEnv()
		if err != nil {
			t.Fatalf("ConfigFromEnv: %v", err)
		}
		if cfg.GRPCAddr != "127.0.0.1:50051" || cfg.HTTPAddr != "127.0.0.1:8080" {
			t.Errorf("default addresses = %q, %q; want loopback defaults", cfg.GRPCAddr, cfg.HTTPAddr)
		}
	})

	t.Run("rejects wildcard with auth disabled", func(t *testing.T) {
		for _, tc := range []struct{ name, grpc, http string }{
			{"empty hosts", ":50051", ":8080"},
			{"ipv4 wildcard", "0.0.0.0:50051", "0.0.0.0:8080"},
			{"ipv6 wildcard", "[::]:50051", "[::]:8080"},
		} {
			t.Run(tc.name, func(t *testing.T) {
				baseEnv(t)
				t.Setenv("TRANCHE_AUTH_MODE", api.AuthModeDisabled)
				t.Setenv("TRANCHE_GRPC_ADDR", tc.grpc)
				t.Setenv("TRANCHE_HTTP_ADDR", tc.http)
				if _, err := api.ConfigFromEnv(); err == nil {
					t.Error("ConfigFromEnv error = nil, want error")
				}
			})
		}
	})

	t.Run("rejects non-loopback with auth disabled", func(t *testing.T) {
		baseEnv(t)
		t.Setenv("TRANCHE_AUTH_MODE", api.AuthModeDisabled)
		t.Setenv("TRANCHE_GRPC_ADDR", "127.0.0.1:50051")
		t.Setenv("TRANCHE_HTTP_ADDR", "192.168.1.10:8080")
		if _, err := api.ConfigFromEnv(); err == nil {
			t.Error("ConfigFromEnv error = nil, want error")
		}
	})

	t.Run("accepts loopback with auth disabled", func(t *testing.T) {
		baseEnv(t)
		t.Setenv("TRANCHE_AUTH_MODE", api.AuthModeDisabled)
		t.Setenv("TRANCHE_GRPC_ADDR", "127.0.0.1:50051")
		t.Setenv("TRANCHE_HTTP_ADDR", "localhost:8080")
		cfg, err := api.ConfigFromEnv()
		if err != nil {
			t.Fatalf("ConfigFromEnv: %v", err)
		}
		if cfg.AuthMode != api.AuthModeDisabled {
			t.Errorf("auth mode = %q, want disabled", cfg.AuthMode)
		}
	})

	t.Run("accepts external address with jwt auth", func(t *testing.T) {
		baseEnv(t)
		t.Setenv("TRANCHE_AUTH_MODE", api.AuthModeJWT)
		t.Setenv("TRANCHE_GRPC_ADDR", "0.0.0.0:50051")
		t.Setenv("TRANCHE_HTTP_ADDR", ":8080")
		t.Setenv("TRANCHE_JWT_ISSUER", "https://issuer.example.com")
		t.Setenv("TRANCHE_JWT_AUDIENCE", "tranche")
		t.Setenv("TRANCHE_JWT_HMAC_SECRET", "0123456789abcdef0123456789abcdef")
		cfg, err := api.ConfigFromEnv()
		if err != nil {
			t.Fatalf("ConfigFromEnv: %v", err)
		}
		if cfg.AuthMode != api.AuthModeJWT || cfg.GRPCAddr != "0.0.0.0:50051" || cfg.HTTPAddr != ":8080" {
			t.Errorf("cfg = %+v", cfg)
		}
	})
}
