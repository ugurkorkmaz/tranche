package testutil

import (
	"context"
	"fmt"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const TestDatabaseURL = "TRANCHE_TEST_DATABASE_URL"

var dbSequence atomic.Int64

// OpenTestDB creates an isolated database whose name starts with prefix,
// skipping the test when TestDatabaseURL is unset. The caller owns migrations
// and any seeding.
func OpenTestDB(t *testing.T, prefix string) (*pgxpool.Pool, *pgxpool.Pool) {
	t.Helper()
	dsn := os.Getenv(TestDatabaseURL)
	if dsn == "" {
		t.Skipf("%s is not set; skipping PostgreSQL integration tests", TestDatabaseURL)
	}
	return OpenTestDBWithDSN(t, context.Background(), prefix, dsn)
}

// OpenTestDBWithDSN is OpenTestDB for callers that already resolved and checked
// the DSN and context.
func OpenTestDBWithDSN(t *testing.T, ctx context.Context, prefix, dsn string) (*pgxpool.Pool, *pgxpool.Pool) {
	t.Helper()
	adminPool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatalf("create admin pool: %v", err)
	}
	t.Cleanup(adminPool.Close)
	if err := adminPool.Ping(ctx); err != nil {
		t.Fatalf("ping admin pool: %v", err)
	}

	dbName := fmt.Sprintf("%s%d_%d", prefix, time.Now().UnixNano(), dbSequence.Add(1))
	quotedDB := pgx.Identifier{dbName}.Sanitize()
	if _, err := adminPool.Exec(ctx, "CREATE DATABASE "+quotedDB); err != nil {
		t.Fatalf("create test database: %v", err)
	}
	t.Cleanup(func() {
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if _, err := adminPool.Exec(cleanupCtx, `
			SELECT pg_terminate_backend(pid)
			FROM pg_stat_activity
			WHERE datname = $1 AND pid <> pg_backend_pid()`, dbName); err != nil {
			t.Errorf("terminate test database connections: %v", err)
			return
		}
		if _, err := adminPool.Exec(cleanupCtx, "DROP DATABASE IF EXISTS "+quotedDB); err != nil {
			t.Errorf("drop test database: %v", err)
		}
	})

	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatalf("parse test database URL: %v", err)
	}
	cfg.ConnConfig.Database = dbName
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatalf("create test pool: %v", err)
	}
	t.Cleanup(pool.Close)
	if err := pool.Ping(ctx); err != nil {
		t.Fatalf("ping test pool: %v", err)
	}
	return pool, adminPool
}
