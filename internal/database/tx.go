package database

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// WithTx runs fn in one PostgreSQL transaction. Use Tx.Scoped to get a module
// handle for each module that writes in the transaction. Local role and
// search_path settings reset on commit or rollback.
func WithTx(ctx context.Context, pool *pgxpool.Pool, fn func(*Tx) error) error {
	if pool == nil {
		return fmt.Errorf("database: pool is nil")
	}
	if fn == nil {
		return fmt.Errorf("database: callback is nil")
	}

	raw, err := pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("database: begin transaction: %w", err)
	}
	defer func() {
		_ = raw.Rollback(ctx)
	}()

	tx := &Tx{tx: raw}
	if err := fn(tx); err != nil {
		return err
	}
	if err := raw.Commit(ctx); err != nil {
		return fmt.Errorf("database: commit transaction: %w", err)
	}
	return nil
}

// WithModuleTx runs fn in a transaction scoped to one module. It is a short
// wrapper around WithTx for tools and tests that touch a single module.
func WithModuleTx(ctx context.Context, pool *pgxpool.Pool, module Module, fn func(*ModuleTx) error) error {
	if fn == nil {
		return fmt.Errorf("database: callback is nil")
	}
	return WithTx(ctx, pool, func(tx *Tx) error {
		scoped, err := tx.Scoped(module)
		if err != nil {
			return err
		}
		return fn(scoped)
	})
}

// Tx is one PostgreSQL transaction that can write to several module schemas.
// Each statement runs under the role and search_path of the module handle it
// uses, so no module ever gets direct table access to another module schema.
type Tx struct {
	tx      pgx.Tx
	current Module
}

// Scoped returns a handle whose statements run as the module capability role
// with a transaction-local search_path set to the module schema.
func (t *Tx) Scoped(module Module) (*ModuleTx, error) {
	if t == nil || t.tx == nil {
		return nil, fmt.Errorf("database: transaction is nil")
	}
	if !module.Valid() {
		return nil, fmt.Errorf("database: unsupported module %q", module)
	}
	return &ModuleTx{tx: t, module: module}, nil
}

func (t *Tx) use(ctx context.Context, module Module) error {
	if t.current == module {
		return nil
	}

	role := pgx.Identifier{module.Role()}.Sanitize()
	if _, err := t.tx.Exec(ctx, "SET LOCAL ROLE "+role); err != nil {
		return fmt.Errorf("database: set role %s: %w", role, err)
	}

	searchPath := pgx.Identifier{module.Schema()}.Sanitize()
	if _, err := t.tx.Exec(ctx, "SELECT set_config('search_path', $1, true)", searchPath); err != nil {
		return fmt.Errorf("database: set search_path for %s: %w", module, err)
	}

	t.current = module
	return nil
}

// ModuleTx is a module-scoped handle on a transaction. Handles are cheap and
// can be created once per module for the whole transaction.
type ModuleTx struct {
	tx     *Tx
	module Module
}

// Module returns the module that owns this handle.
func (m *ModuleTx) Module() Module {
	return m.module
}

// Exec runs a statement as the module role.
func (m *ModuleTx) Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error) {
	if err := m.tx.use(ctx, m.module); err != nil {
		return pgconn.CommandTag{}, err
	}
	return m.tx.tx.Exec(ctx, sql, args...)
}

// Query runs a query as the module role.
func (m *ModuleTx) Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error) {
	if err := m.tx.use(ctx, m.module); err != nil {
		return nil, err
	}
	return m.tx.tx.Query(ctx, sql, args...)
}

// QueryRow runs a query expected to return at most one row as the module role.
func (m *ModuleTx) QueryRow(ctx context.Context, sql string, args ...any) pgx.Row {
	if err := m.tx.use(ctx, m.module); err != nil {
		return errorRow{err: err}
	}
	return m.tx.tx.QueryRow(ctx, sql, args...)
}

type errorRow struct {
	err error
}

func (r errorRow) Scan(dest ...any) error {
	return r.err
}

// IsUniqueViolation reports whether err is or wraps a PostgreSQL unique
// violation (SQLSTATE 23505).
func IsUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}
