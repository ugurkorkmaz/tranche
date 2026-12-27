package api_test

import (
	"context"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ugurkorkmaz/tranche/internal/api"
	"github.com/ugurkorkmaz/tranche/internal/simulator"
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

func TestNewServerRejectsEquivalentSimDatabaseURLs(t *testing.T) {
	db := openDummyAPIPool(t)
	mainURL := "postgres://postgres:postgres@localhost:5432/tranche?sslmode=disable"
	aliases := []string{
		mainURL,
		"postgres://postgres:postgres@127.0.0.1:5432/tranche",
		"postgres://postgres:postgres@localhost/tranche",
		"postgres://postgres:postgres@localhost:5432/tranche?sslmode=require",
	}
	for _, alias := range aliases {
		t.Setenv(simulator.EnvMigrationDatabase, "")
		_, err := api.NewServer(api.Config{
			DatabaseURL:    mainURL,
			SimDatabaseURL: alias,
			GRPCAddr:       "127.0.0.1:0",
			HTTPAddr:       "127.0.0.1:0",
			DemoMode:       true,
		}, db)
		if err == nil || !strings.Contains(err.Error(), "must differ") {
			t.Errorf("NewServer with alias %q err = %v; want must differ error", alias, err)
		}
	}
}

func TestNewServerRejectsSimDatabaseMatchingMigrationURL(t *testing.T) {
	db := openDummyAPIPool(t)
	t.Setenv(simulator.EnvMigrationDatabase, "postgres://postgres:postgres@127.0.0.1/tranche_sim?sslmode=disable")
	_, err := api.NewServer(api.Config{
		DatabaseURL:    "postgres://postgres:postgres@localhost:5432/tranche",
		SimDatabaseURL: "postgres://postgres:postgres@localhost:5432/tranche_sim",
		GRPCAddr:       "127.0.0.1:0",
		HTTPAddr:       "127.0.0.1:0",
		DemoMode:       true,
	}, db)
	if err == nil || !strings.Contains(err.Error(), simulator.EnvMigrationDatabase) {
		t.Fatalf("NewServer migration URL match err = %v; want isolation error", err)
	}
}

func TestNewServerAcceptsDistinctSimDatabaseURL(t *testing.T) {
	db := openDummyAPIPool(t)
	t.Setenv(simulator.EnvMigrationDatabase, "")
	_, err := api.NewServer(api.Config{
		DatabaseURL:    "postgres://postgres:postgres@localhost:5432/tranche",
		SimDatabaseURL: "postgres://postgres:postgres@127.0.0.1:1/tranche_sim?sslmode=disable",
		GRPCAddr:       "127.0.0.1:0",
		HTTPAddr:       "127.0.0.1:0",
		DemoMode:       true,
	}, db)
	if err != nil && strings.Contains(err.Error(), "must differ") {
		t.Fatalf("distinct simulation database rejected: %v", err)
	}
}
