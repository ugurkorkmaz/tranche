package database

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// WithModuleTx runs fn in a transaction that uses the module capability role
// and a transaction-local search_path. Both settings reset on commit or
// rollback, so a pooled connection never leaks module context.
func WithModuleTx(ctx context.Context, pool *pgxpool.Pool, module Module, fn func(pgx.Tx) error) error {
	if !module.Valid() {
		return fmt.Errorf("database: unsupported module %q", module)
	}
	if pool == nil {
		return fmt.Errorf("database: pool is nil")
	}
	if fn == nil {
		return fmt.Errorf("database: callback is nil")
	}

	tx, err := pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("database: begin %s transaction: %w", module, err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	role := pgx.Identifier{module.Role()}.Sanitize()
	if _, err := tx.Exec(ctx, "SET LOCAL ROLE "+role); err != nil {
		return fmt.Errorf("database: set role %s: %w", role, err)
	}

	searchPath := pgx.Identifier{module.Schema()}.Sanitize()
	if _, err := tx.Exec(ctx, "SELECT set_config('search_path', $1, true)", searchPath); err != nil {
		return fmt.Errorf("database: set search_path for %s: %w", module, err)
	}

	if err := fn(tx); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("database: commit %s transaction: %w", module, err)
	}
	return nil
}
