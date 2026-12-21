package database_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ugurkorkmaz/tranche/internal/database"
)

const envTestDatabaseURL = "TRANCHE_TEST_DATABASE_URL"

var expectedTables = map[database.Module][]string{
	database.Ledger:     {"accounts", "entries", "idempotency_keys", "snapshots", "transactions"},
	database.Pool:       {"allocations", "exits", "pools", "quotas", "revisions", "schedules", "transfers"},
	database.Liquidity:  {"bridge_facilities", "bridge_tranches", "reserves", "slip_events"},
	database.Collateral: {"actions", "collaterals", "defaults", "liens", "valuations"},
	database.Policy:     {"eval_traces", "policies", "policy_versions"},
	database.Runtime:    {"audit_logs", "branches", "outbox_events", "sim_runs", "virtual_clock"},
}

var appendOnlyTables = map[database.Module][]string{
	database.Ledger:     {"accounts", "entries", "idempotency_keys", "snapshots", "transactions"},
	database.Pool:       {"revisions"},
	database.Liquidity:  {"slip_events"},
	database.Collateral: {"valuations"},
	database.Policy:     {"eval_traces"},
	database.Runtime:    {"audit_logs"},
}

var expectedAccountCodes = []string{
	"bridge_clearing",
	"bridge_fee_expense",
	"bridge_payable",
	"escrow_collateral",
	"exit_settlement",
	"org_fee_receivable",
	"org_fee_revenue",
	"pool_cash",
	"reserve_buffer",
}

func TestDatabaseFoundation(t *testing.T) {
	dsn := os.Getenv(envTestDatabaseURL)
	if dsn == "" {
		t.Skipf("%s is not set; skipping PostgreSQL integration tests", envTestDatabaseURL)
	}

	ctx := context.Background()
	adminPool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatalf("create admin pool: %v", err)
	}
	t.Cleanup(adminPool.Close)
	if err := adminPool.Ping(ctx); err != nil {
		t.Fatalf("ping admin pool: %v", err)
	}

	dbName := fmt.Sprintf("tranche_test_%d", time.Now().UnixNano())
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
	defer pool.Close()
	if err := pool.Ping(ctx); err != nil {
		t.Fatalf("ping test database: %v", err)
	}

	results, err := database.Migrate(ctx, pool)
	if err != nil {
		t.Fatalf("run migrations: %v", err)
	}
	if len(results) != 8 {
		t.Fatalf("applied %d migrations, want 8", len(results))
	}

	results, err = database.Migrate(ctx, pool)
	if err != nil {
		t.Fatalf("run migrations again: %v", err)
	}
	if len(results) != 0 {
		t.Fatalf("second migration run applied %d migrations, want 0", len(results))
	}

	t.Run("schemas and tables", func(t *testing.T) {
		checkSchemasAndTables(t, ctx, pool)
	})
	t.Run("roles and grants", func(t *testing.T) {
		checkRolesAndGrants(t, ctx, pool)
	})
	t.Run("module transaction boundary", func(t *testing.T) {
		checkModuleTransactions(t, ctx, dsn, dbName)
	})
	t.Run("ledger invariants", func(t *testing.T) {
		checkLedgerInvariants(t, ctx, pool)
	})
	t.Run("runtime writes", func(t *testing.T) {
		checkRuntimeWrites(t, ctx, pool)
	})
}

func checkSchemasAndTables(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	t.Helper()

	wantSchemas := make([]string, 0, len(database.Modules))
	for _, module := range database.Modules {
		wantSchemas = append(wantSchemas, module.Schema())
	}
	slices.Sort(wantSchemas)

	rows, err := pool.Query(ctx, `
		SELECT nspname
		FROM pg_catalog.pg_namespace
		WHERE nspname = ANY($1)
		ORDER BY nspname`, wantSchemas)
	if err != nil {
		t.Fatalf("query schemas: %v", err)
	}
	gotSchemas, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatalf("collect schemas: %v", err)
	}
	if !slices.Equal(gotSchemas, wantSchemas) {
		t.Fatalf("schemas = %v, want %v", gotSchemas, wantSchemas)
	}

	rows, err = pool.Query(ctx, `
		SELECT nspname
		FROM pg_catalog.pg_namespace
		WHERE nspname <> 'information_schema'
		  AND nspname NOT LIKE 'pg\_%' ESCAPE '\'
		  AND nspname LIKE '%\_schema' ESCAPE '\'`)
	if err != nil {
		t.Fatalf("query bad schema names: %v", err)
	}
	badSchemas, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatalf("collect bad schema names: %v", err)
	}
	if len(badSchemas) != 0 {
		t.Fatalf("schema names ending with _schema: %v", badSchemas)
	}

	for _, module := range database.Modules {
		rows, err := pool.Query(ctx, `
			SELECT tablename
			FROM pg_catalog.pg_tables
			WHERE schemaname = $1
			ORDER BY tablename`, module.Schema())
		if err != nil {
			t.Fatalf("query %s tables: %v", module, err)
		}
		got, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			t.Fatalf("collect %s tables: %v", module, err)
		}
		want := slices.Clone(expectedTables[module])
		slices.Sort(want)
		if !slices.Equal(got, want) {
			t.Errorf("%s tables = %v, want %v", module, got, want)
		}
	}

	rows, err = pool.Query(ctx, `SELECT code FROM ledger.accounts ORDER BY code`)
	if err != nil {
		t.Fatalf("query chart of accounts: %v", err)
	}
	codes, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatalf("collect chart of accounts: %v", err)
	}
	if !slices.Equal(codes, expectedAccountCodes) {
		t.Errorf("chart of accounts = %v, want %v", codes, expectedAccountCodes)
	}

	var floatColumns int
	if err := pool.QueryRow(ctx, `
		SELECT count(*)
		FROM information_schema.columns
		WHERE table_schema = ANY($1)
		  AND data_type IN ('real', 'double precision')`, wantSchemas).Scan(&floatColumns); err != nil {
		t.Fatalf("query float columns: %v", err)
	}
	if floatColumns != 0 {
		t.Errorf("found %d floating-point columns; money must use scaled integers", floatColumns)
	}
}

func checkRolesAndGrants(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	t.Helper()

	moduleSchemas := make([]string, 0, len(database.Modules))
	for _, module := range database.Modules {
		moduleSchemas = append(moduleSchemas, module.Schema())
	}

	for _, module := range database.Modules {
		role := module.Role()

		var canLogin, isSuper, canCreateDB, canCreateRole, canReplicate, bypassRLS bool
		err := pool.QueryRow(ctx, `
			SELECT rolcanlogin, rolsuper, rolcreatedb, rolcreaterole, rolreplication, rolbypassrls
			FROM pg_catalog.pg_roles
			WHERE rolname = $1`, role).Scan(
			&canLogin, &isSuper, &canCreateDB, &canCreateRole, &canReplicate, &bypassRLS,
		)
		if err != nil {
			t.Fatalf("query role %s: %v", role, err)
		}
		if canLogin || isSuper || canCreateDB || canCreateRole || canReplicate || bypassRLS {
			t.Errorf("role %s has unsafe attributes: login=%v super=%v createdb=%v createrole=%v replication=%v bypassrls=%v",
				role, canLogin, isSuper, canCreateDB, canCreateRole, canReplicate, bypassRLS)
		}

		if !hasSchemaPrivilege(t, ctx, pool, role, module.Schema(), "USAGE") {
			t.Errorf("%s lacks USAGE on own schema %s", role, module)
		}
		if hasSchemaPrivilege(t, ctx, pool, role, module.Schema(), "CREATE") {
			t.Errorf("%s has CREATE on own schema %s", role, module)
		}
		if hasSchemaPrivilege(t, ctx, pool, role, "public", "USAGE") {
			t.Errorf("%s has USAGE on public schema", role)
		}

		for _, other := range database.Modules {
			if other == module {
				continue
			}
			if hasSchemaPrivilege(t, ctx, pool, role, other.Schema(), "USAGE") {
				t.Errorf("%s has USAGE on other schema %s", role, other)
			}
			if hasSchemaPrivilege(t, ctx, pool, role, other.Schema(), "CREATE") {
				t.Errorf("%s has CREATE on other schema %s", role, other)
			}
			if hasAnyTablePrivilege(t, ctx, pool, role, other.Schema()) {
				t.Errorf("%s has a table privilege on other schema %s", role, other)
			}
		}

		for _, table := range expectedTables[module] {
			name := module.Schema() + "." + table
			if !hasTablePrivilege(t, ctx, pool, role, name, "SELECT") {
				t.Errorf("%s lacks SELECT on %s", role, name)
			}
			if !hasTablePrivilege(t, ctx, pool, role, name, "INSERT") {
				t.Errorf("%s lacks INSERT on %s", role, name)
			}
			for _, forbidden := range []string{"DELETE", "TRUNCATE", "REFERENCES", "TRIGGER"} {
				if hasTablePrivilege(t, ctx, pool, role, name, forbidden) {
					t.Errorf("%s has %s on %s", role, forbidden, name)
				}
			}
			wantUpdate := !slices.Contains(appendOnlyTables[module], table)
			if got := hasTablePrivilege(t, ctx, pool, role, name, "UPDATE"); got != wantUpdate {
				t.Errorf("%s UPDATE on %s = %v, want %v", role, name, got, wantUpdate)
			}
		}

		var canConnect, canTemp, canCreate bool
		err = pool.QueryRow(ctx, `
			SELECT
				has_database_privilege($1, current_database(), 'CONNECT'),
				has_database_privilege($1, current_database(), 'TEMP'),
				has_database_privilege($1, current_database(), 'CREATE')`, role).Scan(
			&canConnect, &canTemp, &canCreate,
		)
		if err != nil {
			t.Fatalf("query database privileges for %s: %v", role, err)
		}
		if !canConnect || canTemp || canCreate {
			t.Errorf("%s database privileges: CONNECT=%v TEMP=%v CREATE=%v, want true/false/false",
				role, canConnect, canTemp, canCreate)
		}
	}

	var publicSchemaGrants bool
	err := pool.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1
			FROM pg_catalog.pg_namespace n
			CROSS JOIN LATERAL pg_catalog.aclexplode(
				COALESCE(n.nspacl, pg_catalog.acldefault('n', n.nspowner))
			) AS acl
			WHERE n.nspname = ANY($1)
			  AND acl.grantee = 0
		)`, append(moduleSchemas, "public")).Scan(&publicSchemaGrants)
	if err != nil {
		t.Fatalf("query PUBLIC schema grants: %v", err)
	}
	if publicSchemaGrants {
		t.Error("PUBLIC has privileges on a module schema or the public schema")
	}

	var publicTableGrants bool
	err = pool.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1
			FROM pg_catalog.pg_class c
			JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace
			CROSS JOIN LATERAL pg_catalog.aclexplode(
				COALESCE(c.relacl, pg_catalog.acldefault('r', c.relowner))
			) AS acl
			WHERE n.nspname = ANY($1)
			  AND c.relkind IN ('r', 'p')
			  AND acl.grantee = 0
		)`, moduleSchemas).Scan(&publicTableGrants)
	if err != nil {
		t.Fatalf("query PUBLIC table grants: %v", err)
	}
	if publicTableGrants {
		t.Error("PUBLIC has table privileges in a module schema")
	}
}

func checkModuleTransactions(t *testing.T, ctx context.Context, dsn, dbName string) {
	t.Helper()

	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatalf("parse single-connection pool config: %v", err)
	}
	cfg.ConnConfig.Database = dbName
	cfg.MaxConns = 1
	singlePool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatalf("create single-connection pool: %v", err)
	}
	defer singlePool.Close()

	var beforeUser, beforePath string
	if err := singlePool.QueryRow(ctx, `
		SELECT current_user, current_setting('search_path')`).Scan(&beforeUser, &beforePath); err != nil {
		t.Fatalf("query connection settings before transaction: %v", err)
	}

	err = database.WithModuleTx(ctx, singlePool, database.Pool, func(tx pgx.Tx) error {
		var user, schema, path string
		if err := tx.QueryRow(ctx, `
			SELECT current_user, current_schema(), current_setting('search_path')`).Scan(&user, &schema, &path); err != nil {
			return err
		}
		if user != database.Pool.Role() {
			t.Errorf("current_user = %q, want %q", user, database.Pool.Role())
		}
		if schema != database.Pool.Schema() {
			t.Errorf("current_schema() = %q, want %q", schema, database.Pool.Schema())
		}
		if path != `"pool"` {
			t.Errorf("search_path = %q, want %q", path, `"pool"`)
		}
		var count int
		return tx.QueryRow(ctx, `SELECT count(*) FROM pools`).Scan(&count)
	})
	if err != nil {
		t.Fatalf("run pool module transaction: %v", err)
	}

	var afterUser, afterPath string
	if err := singlePool.QueryRow(ctx, `
		SELECT current_user, current_setting('search_path')`).Scan(&afterUser, &afterPath); err != nil {
		t.Fatalf("query connection settings after transaction: %v", err)
	}
	if afterUser != beforeUser || afterPath != beforePath {
		t.Errorf("transaction settings leaked: before %q/%q, after %q/%q",
			beforeUser, beforePath, afterUser, afterPath)
	}

	err = database.WithModuleTx(ctx, singlePool, database.Pool, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `SELECT count(*) FROM ledger.accounts`)
		return err
	})
	requirePgCode(t, err, "42501")

	err = database.WithModuleTx(ctx, singlePool, database.Pool, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `SELECT count(*) FROM public.goose_db_version`)
		return err
	})
	requirePgCode(t, err, "42501")

	for _, module := range database.Modules {
		other := database.Modules[(slices.Index(database.Modules, module)+1)%len(database.Modules)]
		query := fmt.Sprintf("SELECT count(*) FROM %s.%s", other.Schema(), expectedTables[other][0])
		err := database.WithModuleTx(ctx, singlePool, module, func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, query)
			return err
		})
		requirePgCode(t, err, "42501")
	}
}

func checkLedgerInvariants(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	t.Helper()

	const balancedKey = "test-balanced-transaction"
	var balancedTxID, balancedEntryID string

	err := database.WithModuleTx(ctx, pool, database.Ledger, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `
			INSERT INTO idempotency_keys (scope, idempotency_key, request_hash)
			VALUES ('test.ledger', $1, $2)`, balancedKey, []byte("balanced-hash")); err != nil {
			return err
		}

		if err := tx.QueryRow(ctx, `
			INSERT INTO transactions (
				idempotency_scope, idempotency_key, description, currency, amount_scale, reason_code
			)
			VALUES ('test.ledger', $1, 'balanced test transfer', 'TRY', 2, 'TEST')
			RETURNING id::text`, balancedKey).Scan(&balancedTxID); err != nil {
			return err
		}

		var cashID, revenueID string
		if err := tx.QueryRow(ctx, `
			SELECT id::text FROM accounts WHERE code = 'pool_cash'`).Scan(&cashID); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `
			SELECT id::text FROM accounts WHERE code = 'org_fee_revenue'`).Scan(&revenueID); err != nil {
			return err
		}

		if err := tx.QueryRow(ctx, `
			INSERT INTO entries (
				transaction_id, account_id, entry_no, debit, credit, currency, amount_scale
			)
			VALUES ($1::uuid, $2::uuid, 1, 1000, 0, 'TRY', 2)
			RETURNING id::text`, balancedTxID, cashID).Scan(&balancedEntryID); err != nil {
			return err
		}

		_, err := tx.Exec(ctx, `
			INSERT INTO entries (
				transaction_id, account_id, entry_no, debit, credit, currency, amount_scale
			)
			VALUES ($1::uuid, $2::uuid, 2, 0, 1000, 'TRY', 2)`, balancedTxID, revenueID)
		return err
	})
	if err != nil {
		t.Fatalf("post balanced ledger transaction: %v", err)
	}

	const unbalancedKey = "test-unbalanced-transaction"
	err = database.WithModuleTx(ctx, pool, database.Ledger, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `
			INSERT INTO idempotency_keys (scope, idempotency_key, request_hash)
			VALUES ('test.ledger', $1, $2)`, unbalancedKey, []byte("unbalanced-hash")); err != nil {
			return err
		}

		var txID, cashID string
		if err := tx.QueryRow(ctx, `
			INSERT INTO transactions (
				idempotency_scope, idempotency_key, description, currency, amount_scale, reason_code
			)
			VALUES ('test.ledger', $1, 'unbalanced test transfer', 'TRY', 2, 'TEST')
			RETURNING id::text`, unbalancedKey).Scan(&txID); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `
			SELECT id::text FROM accounts WHERE code = 'pool_cash'`).Scan(&cashID); err != nil {
			return err
		}

		_, err := tx.Exec(ctx, `
			INSERT INTO entries (
				transaction_id, account_id, entry_no, debit, credit, currency, amount_scale
			)
			VALUES ($1::uuid, $2::uuid, 1, 500, 0, 'TRY', 2)`, txID, cashID)
		return err
	})
	requirePgCode(t, err, "23514")

	var committed int
	if err := pool.QueryRow(ctx, `
		SELECT count(*) FROM ledger.transactions WHERE idempotency_key = $1`, unbalancedKey).Scan(&committed); err != nil {
		t.Fatalf("query unbalanced transaction: %v", err)
	}
	if committed != 0 {
		t.Errorf("unbalanced transaction committed %d rows, want 0", committed)
	}

	_, err = pool.Exec(ctx, `
		UPDATE ledger.entries SET debit = debit + 1 WHERE id = $1::uuid`, balancedEntryID)
	requirePgCode(t, err, "55000")

	_, err = pool.Exec(ctx, `
		DELETE FROM ledger.transactions WHERE id = $1::uuid`, balancedTxID)
	requirePgCode(t, err, "55000")
}

func checkRuntimeWrites(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	t.Helper()

	err := database.WithModuleTx(ctx, pool, database.Runtime, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `
			INSERT INTO outbox_events (aggregate_type, aggregate_id, event_type, dedupe_key)
			VALUES ('quota', $1::uuid, 'QuotaActivated', 'quota-1-activated')`,
			"00000000-0000-0000-0000-000000000001"); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `
			INSERT INTO audit_logs (actor_ref, action, entity_type)
			VALUES ('test', 'smoke', 'quota')`)
		return err
	})
	if err != nil {
		t.Fatalf("write runtime outbox and audit rows: %v", err)
	}

	_, err = pool.Exec(ctx, `UPDATE runtime.audit_logs SET action = 'changed'`)
	requirePgCode(t, err, "55000")
}

func hasSchemaPrivilege(t *testing.T, ctx context.Context, pool *pgxpool.Pool, role, schema, privilege string) bool {
	t.Helper()
	var ok bool
	err := pool.QueryRow(ctx, `
		SELECT has_schema_privilege($1, $2, $3)`, role, schema, privilege).Scan(&ok)
	if err != nil {
		t.Fatalf("query schema privilege %s on %s for %s: %v", privilege, schema, role, err)
	}
	return ok
}

func hasTablePrivilege(t *testing.T, ctx context.Context, pool *pgxpool.Pool, role, table, privilege string) bool {
	t.Helper()
	var ok bool
	err := pool.QueryRow(ctx, `
		SELECT has_table_privilege($1, $2, $3)`, role, table, privilege).Scan(&ok)
	if err != nil {
		t.Fatalf("query table privilege %s on %s for %s: %v", privilege, table, role, err)
	}
	return ok
}

func hasAnyTablePrivilege(t *testing.T, ctx context.Context, pool *pgxpool.Pool, role, schema string) bool {
	t.Helper()
	var ok bool
	err := pool.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1
			FROM pg_catalog.pg_class c
			JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace
			CROSS JOIN unnest(ARRAY[
				'SELECT', 'INSERT', 'UPDATE', 'DELETE', 'TRUNCATE', 'REFERENCES', 'TRIGGER'
			]) AS p(privilege)
			WHERE n.nspname = $2
			  AND c.relkind IN ('r', 'p')
			  AND has_table_privilege($1, format('%I.%I', n.nspname, c.relname), p.privilege)
		)`, role, schema).Scan(&ok)
	if err != nil {
		t.Fatalf("query cross-schema table privilege for %s on %s: %v", role, schema, err)
	}
	return ok
}

func requirePgCode(t *testing.T, err error, code string) {
	t.Helper()
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) {
		t.Fatalf("error = %v, want PostgreSQL error code %s", err, code)
	}
	if pgErr.Code != code {
		t.Fatalf("PostgreSQL error code = %s (%s), want %s", pgErr.Code, pgErr.Message, code)
	}
}
