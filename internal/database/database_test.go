package database_test

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"

	"github.com/ugurkorkmaz/tranche/internal/database"
	"github.com/ugurkorkmaz/tranche/internal/database/migrations"
	"github.com/ugurkorkmaz/tranche/internal/ledger"
	"github.com/ugurkorkmaz/tranche/internal/testutil"
)

const envTestDatabaseURL = "TRANCHE_TEST_DATABASE_URL"

var expectedTables = map[database.Module][]string{
	database.Ledger:     {"accounts", "entries", "idempotency_keys", "pool_ledgers", "reversal_links", "snapshots", "transaction_attributions", "transactions"},
	database.Pool:       {"allocations", "campaigns", "draw_entries", "draws", "exit_installments", "exits", "payments", "pools", "quotas", "revisions", "schedules", "transfers"},
	database.Liquidity:  {"bridge_facilities", "bridge_tranches", "reserves", "slip_events"},
	database.Collateral: {"actions", "collaterals", "defaults", "liens", "valuations"},
	database.Policy:     {"eval_traces", "policies", "policy_bindings", "policy_snapshots", "policy_versions", "signing_keys"},
	database.Runtime:    {"audit_logs", "branches", "entity_states", "leases", "outbox_events", "state_transitions", "virtual_clock"},
}

var appendOnlyTables = map[database.Module][]string{
	database.Ledger:     {"accounts", "entries", "idempotency_keys", "reversal_links", "snapshots", "transaction_attributions", "transactions"},
	database.Pool:       {"draw_entries", "draws", "payments", "revisions"},
	database.Liquidity:  {"slip_events"},
	database.Collateral: {"valuations"},
	database.Policy:     {"eval_traces", "policy_snapshots"},
	database.Runtime:    {"audit_logs", "state_transitions"},
}

var expectedAccountCodes = []string{
	"bridge_clearing",
	"bridge_fee_expense",
	"bridge_payable",
	"escrow_collateral",
	"exit_settlement",
	"opening_balance_equity",
	"org_fee_receivable",
	"org_fee_revenue",
	"participant_savings",
	"pool_cash",
	"pool_retained_surplus",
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
	if len(results) != 28 {
		t.Fatalf("applied %d migrations, want 28", len(results))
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
	t.Run("coordinator transactions", func(t *testing.T) {
		checkCoordinatorTransactions(t, ctx, pool, adminPool, dsn, dbName)
	})
	t.Run("ledger invariants", func(t *testing.T) {
		checkLedgerInvariants(t, ctx, pool)
	})
	t.Run("ledger idempotency", func(t *testing.T) {
		checkLedgerIdempotency(t, ctx, pool)
	})
	t.Run("pool draws and exits", func(t *testing.T) {
		checkPoolDeliveryAndExits(t, ctx, pool)
	})
	t.Run("policy snapshots", func(t *testing.T) {
		checkPolicySnapshots(t, ctx, pool)
	})
	t.Run("policy bindings", func(t *testing.T) {
		checkPolicyBindings(t, ctx, pool)
	})
	t.Run("runtime leases", func(t *testing.T) {
		checkRuntimeLeases(t, ctx, pool)
	})
	t.Run("runtime writes", func(t *testing.T) {
		checkRuntimeWrites(t, ctx, pool)
	})
}

func TestLedgerReversalLinksMigration(t *testing.T) {
	dsn := os.Getenv(envTestDatabaseURL)
	if dsn == "" {
		t.Skipf("%s is not set; skipping PostgreSQL integration tests", envTestDatabaseURL)
	}
	ctx := context.Background()

	insertFixture := func(t *testing.T, pool *pgxpool.Pool, scope, key string, reference any) string {
		t.Helper()
		if _, err := pool.Exec(ctx, `
			INSERT INTO ledger.idempotency_keys (scope, idempotency_key, request_hash)
			VALUES ($1, $2, $3)`, scope, key, []byte("fixture-hash-"+key)); err != nil {
			t.Fatalf("insert fixture idempotency key %s: %v", key, err)
		}
		var id string
		if err := pool.QueryRow(ctx, `
			INSERT INTO ledger.transactions (
				idempotency_scope, idempotency_key, reference, description,
				currency, amount_scale, reason_code
			)
			VALUES ($1, $2, $3, 'legacy fixture transaction', 'TRY', 2, 'TEST')
			RETURNING id::text`, scope, key, reference).Scan(&id); err != nil {
			t.Fatalf("insert fixture transaction %s: %v", key, err)
		}
		return id
	}

	runMigration := func(t *testing.T, pool *pgxpool.Pool, upTo int64) error {
		t.Helper()
		sqlDB := stdlib.OpenDBFromPool(pool)
		defer sqlDB.Close()
		provider, err := goose.NewProvider(goose.DialectPostgres, sqlDB, migrations.FS)
		if err != nil {
			t.Fatalf("create migration provider: %v", err)
		}
		if upTo > 0 {
			if _, err := provider.UpTo(ctx, upTo); err != nil {
				t.Fatalf("migrate up to %d: %v", upTo, err)
			}
			return nil
		}
		_, err = provider.Up(ctx)
		return err
	}

	t.Run("backfills exact canonical references only", func(t *testing.T) {
		pool := openFreshDatabasePool(t, ctx, dsn)
		runMigration(t, pool, 25)

		originalID := insertFixture(t, pool, ledger.ScopePostTransaction, "legacy-original", "INV-LEGACY-1")
		insertFixture(t, pool, ledger.ScopePostTransaction, "legacy-spoof-canonical", "reversal:"+originalID)
		insertFixture(t, pool, ledger.ScopePostTransaction, "legacy-spoof-custom", "custom-reversal-ref")
		canonicalReversalID := insertFixture(t, pool, ledger.ScopeReverseTransaction, "legacy-canonical", "reversal:"+originalID)

		if err := runMigration(t, pool, 0); err != nil {
			t.Fatalf("apply reversal links migration: %v", err)
		}
		rows, err := pool.Query(ctx, `
			SELECT original_transaction_id::text, reversal_transaction_id::text
			FROM ledger.reversal_links`)
		if err != nil {
			t.Fatalf("query reversal links: %v", err)
		}
		type link struct{ original, reversal string }
		links, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (link, error) {
			var item link
			err := row.Scan(&item.original, &item.reversal)
			return item, err
		})
		if err != nil {
			t.Fatalf("collect reversal links: %v", err)
		}
		if len(links) != 1 || links[0].original != originalID || links[0].reversal != canonicalReversalID {
			t.Errorf("reversal links = %+v, want only %s -> %s", links, originalID, canonicalReversalID)
		}
		var reference string
		if err := pool.QueryRow(ctx, `
			SELECT COALESCE(reference, '') FROM ledger.transactions WHERE id = $1::uuid`,
			originalID).Scan(&reference); err != nil {
			t.Fatalf("read original transaction: %v", err)
		}
		if reference != "INV-LEGACY-1" {
			t.Errorf("original reference = %q, want INV-LEGACY-1 unchanged", reference)
		}
	})

	t.Run("fails on custom-reference legacy reversal", func(t *testing.T) {
		pool := openFreshDatabasePool(t, ctx, dsn)
		runMigration(t, pool, 25)

		originalID := insertFixture(t, pool, ledger.ScopePostTransaction, "legacy-custom-original", "INV-CUSTOM")
		insertFixture(t, pool, ledger.ScopeReverseTransaction, "legacy-custom-reversal", "custom-reversal-ref")
		_ = originalID

		err := runMigration(t, pool, 0)
		if err == nil || !strings.Contains(err.Error(), "manual reconciliation is required") {
			t.Fatalf("migration error = %v, want manual reconciliation failure", err)
		}
		var linksTable any
		if err := pool.QueryRow(ctx, `SELECT to_regclass('ledger.reversal_links')`).Scan(&linksTable); err != nil {
			t.Fatalf("query reversal_links regclass: %v", err)
		}
		if linksTable != nil {
			t.Errorf("ledger.reversal_links exists after failed migration, want rollback")
		}
	})

	t.Run("fails on duplicate legacy reversals", func(t *testing.T) {
		pool := openFreshDatabasePool(t, ctx, dsn)
		runMigration(t, pool, 25)

		originalID := insertFixture(t, pool, ledger.ScopePostTransaction, "legacy-dup-original", "INV-DUP")
		insertFixture(t, pool, ledger.ScopeReverseTransaction, "legacy-dup-1", "reversal:"+originalID)
		insertFixture(t, pool, ledger.ScopeReverseTransaction, "legacy-dup-2", "reversal:"+originalID)

		err := runMigration(t, pool, 0)
		if err == nil || !strings.Contains(err.Error(), "duplicate legacy reversals") {
			t.Fatalf("migration error = %v, want duplicate legacy reversals", err)
		}
		var linksTable any
		if err := pool.QueryRow(ctx, `SELECT to_regclass('ledger.reversal_links')`).Scan(&linksTable); err != nil {
			t.Fatalf("query reversal_links regclass: %v", err)
		}
		if linksTable != nil {
			t.Errorf("ledger.reversal_links exists after failed migration, want rollback")
		}
	})

	t.Run("fails on dangling canonical reference", func(t *testing.T) {
		pool := openFreshDatabasePool(t, ctx, dsn)
		runMigration(t, pool, 25)

		insertFixture(t, pool, ledger.ScopeReverseTransaction, "legacy-dangling",
			"reversal:00000000-0000-0000-0000-000000000000")

		err := runMigration(t, pool, 0)
		if err == nil || !strings.Contains(err.Error(), "no matching original transaction") {
			t.Fatalf("migration error = %v, want no matching original transaction", err)
		}
	})
}

func TestLedgerPoolCashMigrationLegacyNoBackfill(t *testing.T) {
	dsn := os.Getenv(envTestDatabaseURL)
	if dsn == "" {
		t.Skipf("%s is not set; skipping PostgreSQL integration tests", envTestDatabaseURL)
	}
	ctx := context.Background()
	pool := openFreshDatabasePool(t, ctx, dsn)

	sqlDB := stdlib.OpenDBFromPool(pool)
	defer sqlDB.Close()
	provider, err := goose.NewProvider(goose.DialectPostgres, sqlDB, migrations.FS)
	if err != nil {
		t.Fatalf("create migration provider: %v", err)
	}
	if _, err := provider.UpTo(ctx, 26); err != nil {
		t.Fatalf("migrate up to 26: %v", err)
	}

	var legacyPoolID, legacyTxID string
	if err := pool.QueryRow(ctx, `
		INSERT INTO pool.pools (
			code, name, currency, amount_scale, delivery_strategy, status, policy_version
		)
		VALUES ('LEGACY-MIG', 'Legacy migration pool', 'TRY', 2, 'SEQUENTIAL', 'ACTIVE', 'v1')
		RETURNING id::text`).Scan(&legacyPoolID); err != nil {
		t.Fatalf("insert legacy pool: %v", err)
	}
	if _, err := pool.Exec(ctx, `
		INSERT INTO ledger.idempotency_keys (scope, idempotency_key, request_hash)
		VALUES ('pool.record_payment', 'legacy-payment-1', $1)`, []byte("legacy-hash")); err != nil {
		t.Fatalf("insert legacy idempotency key: %v", err)
	}
	if err := pool.QueryRow(ctx, `
		INSERT INTO ledger.transactions (
			idempotency_scope, idempotency_key, description, currency, amount_scale, reason_code
		)
		VALUES ('pool.record_payment', 'legacy-payment-1', 'legacy payment', 'TRY', 2, 'QUOTA_PAYMENT')
		RETURNING id::text`).Scan(&legacyTxID); err != nil {
		t.Fatalf("insert legacy transaction: %v", err)
	}
	if _, err := pool.Exec(ctx, `
		INSERT INTO ledger.entries (
			transaction_id, account_id, entry_no, debit, credit, currency, amount_scale
		)
		SELECT $1::uuid, a.id, CASE WHEN a.code = 'pool_cash' THEN 1 ELSE 2 END,
		       CASE WHEN a.code = 'pool_cash' THEN 900 ELSE 0 END,
		       CASE WHEN a.code = 'org_fee_revenue' THEN 900 ELSE 0 END,
		       'TRY', 2
		FROM ledger.accounts a
		WHERE a.code IN ('pool_cash', 'org_fee_revenue')`, legacyTxID); err != nil {
		t.Fatalf("insert legacy entries: %v", err)
	}
	var entriesBefore int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM ledger.entries`).Scan(&entriesBefore); err != nil {
		t.Fatalf("count legacy entries: %v", err)
	}

	if _, err := provider.Up(ctx); err != nil {
		t.Fatalf("apply pool cash migration: %v", err)
	}
	var poolLedgers, attributions, entriesAfter int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM ledger.pool_ledgers`).Scan(&poolLedgers); err != nil {
		t.Fatalf("count pool ledgers: %v", err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM ledger.transaction_attributions`).Scan(&attributions); err != nil {
		t.Fatalf("count attributions: %v", err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM ledger.entries`).Scan(&entriesAfter); err != nil {
		t.Fatalf("count entries after migration: %v", err)
	}
	if poolLedgers != 0 || attributions != 0 {
		t.Errorf("backfilled pool_ledgers=%d attributions=%d, want 0/0", poolLedgers, attributions)
	}
	if entriesAfter != entriesBefore {
		t.Errorf("entries after migration = %d, want %d immutable rows", entriesAfter, entriesBefore)
	}
	var legacyDebit int64
	if err := pool.QueryRow(ctx, `
		SELECT e.debit::bigint
		FROM ledger.entries e
		JOIN ledger.accounts a ON a.id = e.account_id
		WHERE e.transaction_id = $1::uuid AND a.code = 'pool_cash'`, legacyTxID).Scan(&legacyDebit); err != nil {
		t.Fatalf("read legacy entry: %v", err)
	}
	if legacyDebit != 900 {
		t.Errorf("legacy pool_cash debit = %d, want 900 unchanged", legacyDebit)
	}
	var accounts int
	if err := pool.QueryRow(ctx, `
		SELECT count(*) FROM ledger.accounts
		WHERE code IN ('opening_balance_equity', 'pool_retained_surplus')`).Scan(&accounts); err != nil {
		t.Fatalf("query new accounts: %v", err)
	}
	if accounts != 2 {
		t.Errorf("new equity accounts = %d, want 2", accounts)
	}
}

func TestDropSimRunsMigration(t *testing.T) {
	dsn := os.Getenv(envTestDatabaseURL)
	if dsn == "" {
		t.Skipf("%s is not set; skipping PostgreSQL integration tests", envTestDatabaseURL)
	}
	ctx := context.Background()
	pool := openFreshDatabasePool(t, ctx, dsn)

	sqlDB := stdlib.OpenDBFromPool(pool)
	defer sqlDB.Close()
	provider, err := goose.NewProvider(goose.DialectPostgres, sqlDB, migrations.FS)
	if err != nil {
		t.Fatalf("create migration provider: %v", err)
	}
	if _, err := provider.UpTo(ctx, 27); err != nil {
		t.Fatalf("migrate up to 27: %v", err)
	}
	if _, err := pool.Exec(ctx, `
		INSERT INTO runtime.sim_runs (name, seed, scenario)
		VALUES ('legacy sim', 7, 'baseline')`); err != nil {
		t.Fatalf("insert legacy sim run: %v", err)
	}
	if _, err := provider.Up(ctx); err != nil {
		t.Fatalf("apply drop sim runs migration: %v", err)
	}
	var table any
	if err := pool.QueryRow(ctx, `SELECT to_regclass('runtime.sim_runs')`).Scan(&table); err != nil {
		t.Fatalf("query sim_runs regclass: %v", err)
	}
	if table != nil {
		t.Errorf("runtime.sim_runs exists after migration, want dropped")
	}
}

func openFreshDatabasePool(t *testing.T, ctx context.Context, dsn string) *pgxpool.Pool {
	t.Helper()
	pool, _ := testutil.OpenTestDBWithDSN(t, ctx, "tranche_migration_test_", dsn)
	return pool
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

		if module == database.Ledger {
			for _, column := range []string{"response_status", "response_body", "completed_at"} {
				if !hasColumnPrivilege(t, ctx, pool, role, "ledger.idempotency_keys", column, "UPDATE") {
					t.Errorf("%s lacks UPDATE on ledger.idempotency_keys.%s", role, column)
				}
			}
			for _, column := range []string{"scope", "idempotency_key", "request_hash", "created_at"} {
				if hasColumnPrivilege(t, ctx, pool, role, "ledger.idempotency_keys", column, "UPDATE") {
					t.Errorf("%s has UPDATE on immutable column ledger.idempotency_keys.%s", role, column)
				}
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

	err = database.WithModuleTx(ctx, singlePool, database.Pool, func(tx *database.ModuleTx) error {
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

	err = database.WithModuleTx(ctx, singlePool, database.Pool, func(tx *database.ModuleTx) error {
		_, err := tx.Exec(ctx, `SELECT count(*) FROM ledger.accounts`)
		return err
	})
	requirePgCode(t, err, "42501")

	err = database.WithModuleTx(ctx, singlePool, database.Pool, func(tx *database.ModuleTx) error {
		_, err := tx.Exec(ctx, `SELECT count(*) FROM public.goose_db_version`)
		return err
	})
	requirePgCode(t, err, "42501")

	for _, module := range database.Modules {
		other := database.Modules[(slices.Index(database.Modules, module)+1)%len(database.Modules)]
		query := fmt.Sprintf("SELECT count(*) FROM %s.%s", other.Schema(), expectedTables[other][0])
		err := database.WithModuleTx(ctx, singlePool, module, func(tx *database.ModuleTx) error {
			_, err := tx.Exec(ctx, query)
			return err
		})
		requirePgCode(t, err, "42501")
	}
}

func checkCoordinatorTransactions(t *testing.T, ctx context.Context, pool, adminPool *pgxpool.Pool, dsn, dbName string) {
	t.Helper()

	coordinatorPool, appRole := openCoordinatorPool(t, ctx, adminPool, dsn, dbName)

	var beforeUser, beforePath string
	var beforePoolUsage bool
	if err := coordinatorPool.QueryRow(ctx, `
		SELECT current_user, current_setting('search_path'), has_schema_privilege('pool', 'USAGE')`).Scan(
		&beforeUser, &beforePath, &beforePoolUsage,
	); err != nil {
		t.Fatalf("query coordinator settings before transaction: %v", err)
	}
	if beforeUser != appRole {
		t.Fatalf("coordinator current_user = %q, want %q", beforeUser, appRole)
	}
	if beforePoolUsage {
		t.Error("coordinator login has direct USAGE on the pool schema before SET ROLE")
	}

	const (
		scope        = "test.coordinator"
		key          = "coordinated-1"
		requestHash  = "coordinator-request-hash"
		responseBody = `{"status":"created"}`
	)
	var poolID string

	err := database.WithTx(ctx, coordinatorPool, func(tx *database.Tx) error {
		ledgerTx, err := tx.Scoped(database.Ledger)
		if err != nil {
			return err
		}
		poolTx, err := tx.Scoped(database.Pool)
		if err != nil {
			return err
		}
		runtimeTx, err := tx.Scoped(database.Runtime)
		if err != nil {
			return err
		}

		checkScope := func(handle *database.ModuleTx, wantUser, wantSchema string) error {
			var user, schema string
			if err := handle.QueryRow(ctx, `SELECT current_user, current_schema()`).Scan(&user, &schema); err != nil {
				return err
			}
			if user != wantUser || schema != wantSchema {
				return fmt.Errorf("active scope = %s/%s, want %s/%s", user, schema, wantUser, wantSchema)
			}
			return nil
		}

		if err := checkScope(ledgerTx, database.Ledger.Role(), database.Ledger.Schema()); err != nil {
			return err
		}

		claim, err := ledger.ClaimIdempotency(ctx, ledgerTx, scope, key, []byte(requestHash))
		if err != nil {
			return err
		}
		if !claim.Claimed || claim.Replay != nil {
			return fmt.Errorf("first claim = %+v, want fresh claim", claim)
		}

		var cashID, revenueID, transactionID string
		if err := ledgerTx.QueryRow(ctx, `
			SELECT id::text FROM accounts WHERE code = 'pool_cash'`).Scan(&cashID); err != nil {
			return err
		}
		if err := ledgerTx.QueryRow(ctx, `
			SELECT id::text FROM accounts WHERE code = 'org_fee_revenue'`).Scan(&revenueID); err != nil {
			return err
		}
		if err := ledgerTx.QueryRow(ctx, `
			INSERT INTO transactions (
				idempotency_scope, idempotency_key, description, currency, amount_scale, reason_code
			)
			VALUES ($1, $2, 'coordinated test transaction', 'TRY', 2, 'TEST_COORDINATOR')
			RETURNING id::text`, scope, key).Scan(&transactionID); err != nil {
			return err
		}
		if _, err := ledgerTx.Exec(ctx, `
			INSERT INTO entries (
				transaction_id, account_id, entry_no, debit, credit, currency, amount_scale
			)
			VALUES
				($1::uuid, $2::uuid, 1, 2500, 0, 'TRY', 2),
				($1::uuid, $3::uuid, 2, 0, 2500, 'TRY', 2)`, transactionID, cashID, revenueID); err != nil {
			return err
		}

		if err := checkScope(poolTx, database.Pool.Role(), database.Pool.Schema()); err != nil {
			return err
		}
		if err := poolTx.QueryRow(ctx, `
			INSERT INTO pools (code, name, currency, amount_scale, delivery_strategy, status, policy_version)
			VALUES ('coord-pool-1', 'Coordinator pool', 'TRY', 2, 'SEQUENTIAL', 'ACTIVE', 'v1')
			RETURNING id::text`).Scan(&poolID); err != nil {
			return err
		}

		if err := checkScope(runtimeTx, database.Runtime.Role(), database.Runtime.Schema()); err != nil {
			return err
		}
		if _, err := runtimeTx.Exec(ctx, `
			INSERT INTO outbox_events (aggregate_type, aggregate_id, event_type, dedupe_key)
			VALUES ('pool', $1::uuid, 'PoolCreated', 'coord-outbox-1')`, poolID); err != nil {
			return err
		}

		if err := checkScope(ledgerTx, database.Ledger.Role(), database.Ledger.Schema()); err != nil {
			return err
		}
		if err := ledger.CompleteIdempotency(ctx, ledgerTx, scope, key, 201, []byte(responseBody)); err != nil {
			return err
		}

		if err := checkScope(poolTx, database.Pool.Role(), database.Pool.Schema()); err != nil {
			return err
		}
		var count int
		if err := poolTx.QueryRow(ctx, `SELECT count(*) FROM pools WHERE code = 'coord-pool-1'`).Scan(&count); err != nil {
			return err
		}
		if count != 1 {
			return fmt.Errorf("pool count inside transaction = %d, want 1", count)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("run coordinator transaction: %v", err)
	}

	checkCount := func(query string, args ...any) int {
		t.Helper()
		var count int
		if err := pool.QueryRow(ctx, query, args...).Scan(&count); err != nil {
			t.Fatalf("query count: %v", err)
		}
		return count
	}
	if got := checkCount(`
		SELECT count(*) FROM ledger.idempotency_keys
		WHERE scope = $1 AND idempotency_key = $2
		  AND completed_at IS NOT NULL AND response_status = 201`, scope, key); got != 1 {
		t.Errorf("completed idempotency rows = %d, want 1", got)
	}
	if got := checkCount(`
		SELECT count(*) FROM ledger.transactions
		WHERE idempotency_scope = $1 AND idempotency_key = $2`, scope, key); got != 1 {
		t.Errorf("ledger transactions = %d, want 1", got)
	}
	if got := checkCount(`
		SELECT count(*) FROM pool.pools WHERE code = 'coord-pool-1'`); got != 1 {
		t.Errorf("pool rows = %d, want 1", got)
	}
	if got := checkCount(`
		SELECT count(*) FROM runtime.outbox_events WHERE dedupe_key = 'coord-outbox-1'`); got != 1 {
		t.Errorf("outbox rows = %d, want 1", got)
	}

	var replay *ledger.IdempotencyReplay
	err = database.WithTx(ctx, coordinatorPool, func(tx *database.Tx) error {
		ledgerTx, err := tx.Scoped(database.Ledger)
		if err != nil {
			return err
		}
		claim, err := ledger.ClaimIdempotency(ctx, ledgerTx, scope, key, []byte(requestHash))
		if err != nil {
			return err
		}
		if claim.Claimed {
			return fmt.Errorf("replay was treated as a fresh claim")
		}
		replay = claim.Replay
		return nil
	})
	if err != nil {
		t.Fatalf("replay coordinator transaction: %v", err)
	}
	if replay == nil || replay.Status != 201 {
		t.Fatalf("replay = %+v, want status 201", replay)
	}
	var replayBody map[string]any
	if err := json.Unmarshal(replay.Body, &replayBody); err != nil {
		t.Fatalf("decode replay body: %v", err)
	}
	if replayBody["status"] != "created" {
		t.Errorf("replay body status = %v, want created", replayBody["status"])
	}

	err = database.WithTx(ctx, coordinatorPool, func(tx *database.Tx) error {
		ledgerTx, err := tx.Scoped(database.Ledger)
		if err != nil {
			return err
		}
		_, err = ledger.ClaimIdempotency(ctx, ledgerTx, scope, key, []byte("different-request-hash"))
		return err
	})
	if !errors.Is(err, ledger.ErrIdempotencyConflict) {
		t.Fatalf("conflicting claim error = %v, want ErrIdempotencyConflict", err)
	}

	rollbackErr := errors.New("rollback coordinator test")
	err = database.WithTx(ctx, coordinatorPool, func(tx *database.Tx) error {
		ledgerTx, err := tx.Scoped(database.Ledger)
		if err != nil {
			return err
		}
		poolTx, err := tx.Scoped(database.Pool)
		if err != nil {
			return err
		}
		runtimeTx, err := tx.Scoped(database.Runtime)
		if err != nil {
			return err
		}

		claim, err := ledger.ClaimIdempotency(ctx, ledgerTx, "test.coordinator.rollback", "rollback-1", []byte("rollback-hash"))
		if err != nil {
			return err
		}
		if !claim.Claimed {
			return fmt.Errorf("rollback claim was not fresh")
		}
		var rollbackPoolID string
		if err := poolTx.QueryRow(ctx, `
			INSERT INTO pools (code, name, currency, amount_scale, delivery_strategy, status, policy_version)
			VALUES ('coord-rollback-pool', 'Rollback pool', 'TRY', 2, 'SEQUENTIAL', 'ACTIVE', 'v1')
			RETURNING id::text`).Scan(&rollbackPoolID); err != nil {
			return err
		}
		if _, err := runtimeTx.Exec(ctx, `
			INSERT INTO outbox_events (aggregate_type, aggregate_id, event_type, dedupe_key)
			VALUES ('pool', $1::uuid, 'PoolCreated', 'coord-rollback-outbox')`, rollbackPoolID); err != nil {
			return err
		}
		return rollbackErr
	})
	if !errors.Is(err, rollbackErr) {
		t.Fatalf("rollback transaction error = %v, want rollback sentinel", err)
	}
	if got := checkCount(`
		SELECT count(*) FROM ledger.idempotency_keys
		WHERE scope = 'test.coordinator.rollback' AND idempotency_key = 'rollback-1'`); got != 0 {
		t.Errorf("rolled-back idempotency rows = %d, want 0", got)
	}
	if got := checkCount(`
		SELECT count(*) FROM pool.pools WHERE code = 'coord-rollback-pool'`); got != 0 {
		t.Errorf("rolled-back pool rows = %d, want 0", got)
	}
	if got := checkCount(`
		SELECT count(*) FROM runtime.outbox_events WHERE dedupe_key = 'coord-rollback-outbox'`); got != 0 {
		t.Errorf("rolled-back outbox rows = %d, want 0", got)
	}

	var afterUser, afterPath string
	var afterPoolUsage bool
	if err := coordinatorPool.QueryRow(ctx, `
		SELECT current_user, current_setting('search_path'), has_schema_privilege('pool', 'USAGE')`).Scan(
		&afterUser, &afterPath, &afterPoolUsage,
	); err != nil {
		t.Fatalf("query coordinator settings after transaction: %v", err)
	}
	if afterUser != beforeUser || afterPath != beforePath || afterPoolUsage != beforePoolUsage {
		t.Errorf("coordinator settings leaked: before %q/%q/%v, after %q/%q/%v",
			beforeUser, beforePath, beforePoolUsage, afterUser, afterPath, afterPoolUsage)
	}
}

func openCoordinatorPool(t *testing.T, ctx context.Context, adminPool *pgxpool.Pool, dsn, dbName string) (*pgxpool.Pool, string) {
	t.Helper()

	var seed [16]byte
	if _, err := rand.Read(seed[:]); err != nil {
		t.Fatalf("generate coordinator credentials: %v", err)
	}
	roleName := "tranche_app_test_" + hex.EncodeToString(seed[:8])
	password := hex.EncodeToString(seed[8:])
	quotedRole := pgx.Identifier{roleName}.Sanitize()
	quotedDB := pgx.Identifier{dbName}.Sanitize()

	if _, err := adminPool.Exec(ctx,
		"CREATE ROLE "+quotedRole+" LOGIN NOINHERIT PASSWORD '"+password+"'"); err != nil {
		t.Fatalf("create coordinator login role: %v", err)
	}

	var coordinatorPool *pgxpool.Pool
	t.Cleanup(func() {
		if coordinatorPool != nil {
			coordinatorPool.Close()
		}
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if _, err := adminPool.Exec(cleanupCtx, "REVOKE ALL ON DATABASE "+quotedDB+" FROM "+quotedRole); err != nil {
			t.Errorf("revoke coordinator database privilege: %v", err)
		}
		if _, err := adminPool.Exec(cleanupCtx,
			"REVOKE tranche_ledger, tranche_pool, tranche_liquidity, tranche_collateral, tranche_policy, tranche_runtime FROM "+quotedRole); err != nil {
			t.Errorf("revoke coordinator module roles: %v", err)
		}
		if _, err := adminPool.Exec(cleanupCtx, "DROP ROLE IF EXISTS "+quotedRole); err != nil {
			t.Errorf("drop coordinator login role: %v", err)
		}
	})

	for _, statement := range []string{
		"GRANT CONNECT ON DATABASE " + quotedDB + " TO " + quotedRole,
		"GRANT tranche_ledger, tranche_pool, tranche_liquidity, tranche_collateral, tranche_policy, tranche_runtime TO " + quotedRole + " WITH INHERIT FALSE, SET TRUE",
	} {
		if _, err := adminPool.Exec(ctx, statement); err != nil {
			t.Fatalf("grant coordinator privileges: %v", err)
		}
	}

	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatalf("parse coordinator pool config: %v", err)
	}
	cfg.ConnConfig.Database = dbName
	cfg.ConnConfig.User = roleName
	cfg.ConnConfig.Password = password
	cfg.MaxConns = 1
	coordinatorPool, err = pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatalf("create coordinator pool: %v", err)
	}
	if err := coordinatorPool.Ping(ctx); err != nil {
		t.Fatalf("ping coordinator pool: %v", err)
	}
	return coordinatorPool, roleName
}

func checkLedgerIdempotency(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	t.Helper()

	const scope = "test.idempotency"
	const key = "key-1"
	hash := []byte("request-hash-1")
	body := []byte(`{"ok":true}`)

	err := database.WithModuleTx(ctx, pool, database.Ledger, func(tx *database.ModuleTx) error {
		claim, err := ledger.ClaimIdempotency(ctx, tx, scope, key, hash)
		if err != nil {
			return err
		}
		if !claim.Claimed || claim.Replay != nil {
			return fmt.Errorf("claim = %+v, want fresh claim", claim)
		}
		return ledger.CompleteIdempotency(ctx, tx, scope, key, 200, body)
	})
	if err != nil {
		t.Fatalf("claim and complete idempotency key: %v", err)
	}

	var replay *ledger.IdempotencyReplay
	err = database.WithModuleTx(ctx, pool, database.Ledger, func(tx *database.ModuleTx) error {
		claim, err := ledger.ClaimIdempotency(ctx, tx, scope, key, hash)
		if err != nil {
			return err
		}
		if claim.Claimed {
			return fmt.Errorf("replay was treated as a fresh claim")
		}
		replay = claim.Replay
		return nil
	})
	if err != nil {
		t.Fatalf("replay idempotency key: %v", err)
	}
	if replay == nil || replay.Status != 200 {
		t.Fatalf("replay = %+v, want status 200", replay)
	}
	var replayBody map[string]any
	if err := json.Unmarshal(replay.Body, &replayBody); err != nil {
		t.Fatalf("decode replay body: %v", err)
	}
	if replayBody["ok"] != true {
		t.Errorf("replay body ok = %v, want true", replayBody["ok"])
	}

	err = database.WithModuleTx(ctx, pool, database.Ledger, func(tx *database.ModuleTx) error {
		_, err := ledger.ClaimIdempotency(ctx, tx, scope, key, []byte("different-hash"))
		return err
	})
	if !errors.Is(err, ledger.ErrIdempotencyConflict) {
		t.Fatalf("conflict error = %v, want ErrIdempotencyConflict", err)
	}

	err = database.WithModuleTx(ctx, pool, database.Ledger, func(tx *database.ModuleTx) error {
		return ledger.CompleteIdempotency(ctx, tx, scope, key, 200, body)
	})
	if !errors.Is(err, ledger.ErrIdempotencyNotClaimed) {
		t.Fatalf("second complete error = %v, want ErrIdempotencyNotClaimed", err)
	}

	err = database.WithModuleTx(ctx, pool, database.Ledger, func(tx *database.ModuleTx) error {
		_, err := tx.Exec(ctx, `
			UPDATE idempotency_keys SET request_hash = $1
			WHERE scope = $2 AND idempotency_key = $3`, []byte("changed"), scope, key)
		return err
	})
	requirePgCode(t, err, "42501")

	_, err = pool.Exec(ctx, `
		UPDATE ledger.idempotency_keys SET response_status = 500
		WHERE scope = $1 AND idempotency_key = $2`, scope, key)
	requirePgCode(t, err, "55000")

	const rollbackKey = "rollback-key"
	rollbackErr := errors.New("rollback idempotency claim")
	err = database.WithModuleTx(ctx, pool, database.Ledger, func(tx *database.ModuleTx) error {
		claim, err := ledger.ClaimIdempotency(ctx, tx, scope, rollbackKey, []byte("rollback-hash"))
		if err != nil {
			return err
		}
		if !claim.Claimed {
			return fmt.Errorf("rollback claim was not fresh")
		}
		return rollbackErr
	})
	if !errors.Is(err, rollbackErr) {
		t.Fatalf("rollback claim error = %v, want rollback sentinel", err)
	}
	var count int
	if err := pool.QueryRow(ctx, `
		SELECT count(*) FROM ledger.idempotency_keys
		WHERE scope = $1 AND idempotency_key = $2`, scope, rollbackKey).Scan(&count); err != nil {
		t.Fatalf("query rolled-back claim: %v", err)
	}
	if count != 0 {
		t.Errorf("rolled-back idempotency rows = %d, want 0", count)
	}

	err = database.WithModuleTx(ctx, pool, database.Ledger, func(tx *database.ModuleTx) error {
		claim, err := ledger.ClaimIdempotency(ctx, tx, scope, rollbackKey, []byte("rollback-hash"))
		if err != nil {
			return err
		}
		if !claim.Claimed {
			return fmt.Errorf("retry claim was not fresh")
		}
		return ledger.CompleteIdempotency(ctx, tx, scope, rollbackKey, 204, nil)
	})
	if err != nil {
		t.Fatalf("retry rolled-back idempotency key: %v", err)
	}
}

func hasColumnPrivilege(t *testing.T, ctx context.Context, pool *pgxpool.Pool, role, table, column, privilege string) bool {
	t.Helper()
	var ok bool
	err := pool.QueryRow(ctx, `
		SELECT has_column_privilege($1, $2, $3, $4)`, role, table, column, privilege).Scan(&ok)
	if err != nil {
		t.Fatalf("query column privilege %s on %s.%s for %s: %v", privilege, table, column, role, err)
	}
	return ok
}

func checkLedgerInvariants(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	t.Helper()

	const balancedKey = "test-balanced-transaction"
	var balancedTxID, balancedEntryID string

	err := database.WithModuleTx(ctx, pool, database.Ledger, func(tx *database.ModuleTx) error {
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
	err = database.WithModuleTx(ctx, pool, database.Ledger, func(tx *database.ModuleTx) error {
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

func checkPoolDeliveryAndExits(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	t.Helper()

	var poolA, poolB, quotaA1, quotaA2, quotaB, drawID, drawEntryID string
	err := database.WithModuleTx(ctx, pool, database.Pool, func(tx *database.ModuleTx) error {
		var err error
		poolA, err = insertTestPool(ctx, tx, "draw-pool-a", "LOTTERY")
		if err != nil {
			return err
		}
		poolB, err = insertTestPool(ctx, tx, "draw-pool-b", "LOTTERY")
		if err != nil {
			return err
		}
		quotaA1, err = insertTestQuota(ctx, tx, poolA, "A-1", "00000000-0000-0000-0000-000000000101", "LOTTERY")
		if err != nil {
			return err
		}
		quotaA2, err = insertTestQuota(ctx, tx, poolA, "A-2", "00000000-0000-0000-0000-000000000102", "LOTTERY")
		if err != nil {
			return err
		}
		quotaB, err = insertTestQuota(ctx, tx, poolB, "B-1", "00000000-0000-0000-0000-000000000103", "LOTTERY")
		if err != nil {
			return err
		}

		if err := tx.QueryRow(ctx, `
			INSERT INTO draws (pool_id, period, draw_no, seed, algorithm, policy_version, reason_code)
			VALUES ($1::uuid, 1, 1, $2, 'sha256-fisher-yates-v1', 'v1', 'LOTTERY_DRAW')
			RETURNING id::text`, poolA, []byte("0123456789abcdef0123456789abcdef")).Scan(&drawID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO draw_entries (draw_id, pool_id, quota_id, position, selected, selected_rank)
			VALUES
				($1::uuid, $2::uuid, $3::uuid, 1, false, NULL),
				($1::uuid, $2::uuid, $4::uuid, 2, true, 1)`,
			drawID, poolA, quotaA1, quotaA2); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `
			SELECT id::text FROM draw_entries
			WHERE draw_id = $1::uuid AND quota_id = $2::uuid`, drawID, quotaA2).Scan(&drawEntryID); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `
			INSERT INTO allocations (
				quota_id, pool_id, period, amount,
				reserve_amount, bridge_amount, slipped_amount, hold_amount,
				currency, amount_scale, state, policy_version, reason_code, draw_entry_id
			)
			VALUES ($1::uuid, $2::uuid, 1, 1000, 1000, 0, 0, 0, 'TRY', 2, 'FUNDED_BY_RESERVE', 'v1', 'TEST_ALLOCATION', $3::uuid)`,
			quotaA2, poolA, drawEntryID)
		return err
	})
	if err != nil {
		t.Fatalf("create lottery draw and allocation: %v", err)
	}

	err = database.WithModuleTx(ctx, pool, database.Pool, func(tx *database.ModuleTx) error {
		_, err := tx.Exec(ctx, `
			INSERT INTO draw_entries (draw_id, pool_id, quota_id, position)
			VALUES ($1::uuid, $2::uuid, $3::uuid, 3)`, drawID, poolA, quotaB)
		return err
	})
	requirePgCode(t, err, "23503")

	_, err = pool.Exec(ctx, `
		UPDATE pool.draws SET algorithm = 'changed' WHERE id = $1::uuid`, drawID)
	requirePgCode(t, err, "55000")
	_, err = pool.Exec(ctx, `
		DELETE FROM pool.draw_entries WHERE id = $1::uuid`, drawEntryID)
	requirePgCode(t, err, "55000")

	var exitID string
	err = database.WithModuleTx(ctx, pool, database.Pool, func(tx *database.ModuleTx) error {
		if err := tx.QueryRow(ctx, `
			INSERT INTO exits (
				quota_id, settlement_mode, installment_trigger, max_months,
				principal_base, withheld_amount, settlement_amount,
				currency, amount_scale, state, policy_version, reason_code
			)
			VALUES ($1::uuid, 'INSTALLMENTS', 'FIXED_DATE', 12, 1000, 100, 900, 'TRY', 2, 'APPROVED', 'v1', 'EARLY_EXIT')
			RETURNING id::text`, quotaA1).Scan(&exitID); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `
			INSERT INTO exit_installments (exit_id, installment_no, amount, currency, amount_scale, due_on)
			VALUES
				($1::uuid, 1, 300, 'TRY', 2, DATE '2027-01-01'),
				($1::uuid, 2, 600, 'TRY', 2, DATE '2027-02-01')`, exitID)
		return err
	})
	if err != nil {
		t.Fatalf("create installment exit: %v", err)
	}

	err = database.WithModuleTx(ctx, pool, database.Pool, func(tx *database.ModuleTx) error {
		if _, err := tx.Exec(ctx, `
			UPDATE exit_installments
			SET status = 'PAID', paid_at = now()
			WHERE exit_id = $1::uuid AND installment_no = 1`, exitID); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `
			UPDATE exits SET paid_amount = 300, state = 'SETTLING' WHERE id = $1::uuid`, exitID)
		return err
	})
	if err != nil {
		t.Fatalf("pay exit installment: %v", err)
	}

	var installmentCount int
	var installmentTotal int64
	if err := pool.QueryRow(ctx, `
		SELECT count(*), COALESCE(SUM(amount), 0)::bigint
		FROM pool.exit_installments
		WHERE exit_id = $1::uuid`, exitID).Scan(&installmentCount, &installmentTotal); err != nil {
		t.Fatalf("query exit installments: %v", err)
	}
	if installmentCount != 2 || installmentTotal != 900 {
		t.Errorf("exit installments = count %d total %d, want count 2 total 900", installmentCount, installmentTotal)
	}

	_, err = pool.Exec(ctx, `
		UPDATE pool.exits SET paid_amount = settlement_amount + 1 WHERE id = $1::uuid`, exitID)
	requirePgCode(t, err, "23514")

	err = database.WithModuleTx(ctx, pool, database.Pool, func(tx *database.ModuleTx) error {
		_, err := tx.Exec(ctx, `
			INSERT INTO exits (
				quota_id, settlement_mode, installment_trigger,
				principal_base, withheld_amount, settlement_amount,
				currency, amount_scale, state, policy_version, reason_code
			)
			VALUES ($1::uuid, 'INSTALLMENTS', 'FIXED_DATE', 1000, 0, 1000, 'TRY', 2, 'APPROVED', 'v1', 'TEST_MISSING_INSTALLMENTS')`, quotaA1)
		return err
	})
	requirePgCode(t, err, "23514")

	err = database.WithModuleTx(ctx, pool, database.Pool, func(tx *database.ModuleTx) error {
		var badExitID string
		if err := tx.QueryRow(ctx, `
			INSERT INTO exits (
				quota_id, settlement_mode, installment_trigger,
				principal_base, withheld_amount, settlement_amount,
				currency, amount_scale, state, policy_version, reason_code
			)
			VALUES ($1::uuid, 'INSTALLMENTS', 'HYBRID', 1000, 0, 1000, 'TRY', 2, 'APPROVED', 'v1', 'TEST_BAD_SUM')
			RETURNING id::text`, quotaA1).Scan(&badExitID); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `
			INSERT INTO exit_installments (exit_id, installment_no, amount, currency, amount_scale)
			VALUES ($1::uuid, 1, 500, 'TRY', 2)`, badExitID)
		return err
	})
	requirePgCode(t, err, "23514")

	err = database.WithModuleTx(ctx, pool, database.Pool, func(tx *database.ModuleTx) error {
		var badExitID string
		if err := tx.QueryRow(ctx, `
			INSERT INTO exits (
				quota_id, settlement_mode,
				principal_base, withheld_amount, settlement_amount,
				currency, amount_scale, state, policy_version, reason_code
			)
			VALUES ($1::uuid, 'LUMP_SUM', 1000, 0, 1000, 'TRY', 2, 'APPROVED', 'v1', 'TEST_LUMP_WITH_INSTALLMENTS')
			RETURNING id::text`, quotaA1).Scan(&badExitID); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `
			INSERT INTO exit_installments (exit_id, installment_no, amount, currency, amount_scale)
			VALUES ($1::uuid, 1, 1000, 'TRY', 2)`, badExitID)
		return err
	})
	requirePgCode(t, err, "23514")

	err = database.WithModuleTx(ctx, pool, database.Pool, func(tx *database.ModuleTx) error {
		_, err := tx.Exec(ctx, `
			INSERT INTO exits (
				quota_id, settlement_mode,
				principal_base, withheld_amount, settlement_amount,
				currency, amount_scale, state, policy_version, reason_code
			)
			VALUES ($1::uuid, 'LUMP_SUM', 1000, 100, 800, 'TRY', 2, 'APPROVED', 'v1', 'TEST_BAD_SPLIT')`, quotaA1)
		return err
	})
	requirePgCode(t, err, "23514")

	var badExitCount int
	if err := pool.QueryRow(ctx, `
		SELECT count(*) FROM pool.exits WHERE reason_code LIKE 'TEST_%'`).Scan(&badExitCount); err != nil {
		t.Fatalf("query rejected exits: %v", err)
	}
	if badExitCount != 0 {
		t.Errorf("rejected exits persisted = %d, want 0", badExitCount)
	}
}

func insertTestPool(ctx context.Context, tx *database.ModuleTx, code, strategy string) (string, error) {
	var id string
	err := tx.QueryRow(ctx, `
		INSERT INTO pools (code, name, currency, amount_scale, delivery_strategy, status, policy_version)
		VALUES ($1, $1, 'TRY', 2, $2, 'ACTIVE', 'v1')
		RETURNING id::text`, code, strategy).Scan(&id)
	return id, err
}

func insertTestQuota(ctx context.Context, tx *database.ModuleTx, poolID, quotaNo, participantID, strategy string) (string, error) {
	var id string
	err := tx.QueryRow(ctx, `
		INSERT INTO quotas (
			pool_id, quota_no, participant_id, state,
			target_amount, installment_amount, installment_count, target_period,
			delivery_strategy, currency, amount_scale, policy_version
		)
		VALUES ($1::uuid, $2, $3::uuid, 'ACTIVE', 12000, 1000, 12, 1, $4, 'TRY', 2, 'v1')
		RETURNING id::text`, poolID, quotaNo, participantID, strategy).Scan(&id)
	return id, err
}

func checkPolicySnapshots(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	t.Helper()

	var policyID, versionID, snapshotID string
	err := database.WithModuleTx(ctx, pool, database.Policy, func(tx *database.ModuleTx) error {
		if _, err := tx.Exec(ctx, `
			INSERT INTO signing_keys (id, algorithm, public_key)
			VALUES ('test-key-1', 'ed25519', $1)`, []byte("test-public-key")); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `
			INSERT INTO policies (policy_key, name, status)
			VALUES ('test.policy', 'Test policy', 'DRAFT')
			RETURNING id::text`).Scan(&policyID); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `
			INSERT INTO policy_versions (
				policy_id, version, expression, input_schema_version, checksum, status
			)
			VALUES ($1::uuid, 1, 'true', 'v1', $2, 'DRAFT')
			RETURNING id::text`, policyID, []byte("draft-checksum")).Scan(&versionID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			UPDATE policy_versions
			SET expression = 'false', checksum = $1
			WHERE id = $2::uuid`, []byte("final-checksum"), versionID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			UPDATE policies SET status = 'ACTIVE' WHERE id = $1::uuid`, policyID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			UPDATE policy_versions
			SET status = 'ACTIVE', activated_at = now()
			WHERE id = $1::uuid`, versionID); err != nil {
			return err
		}
		return tx.QueryRow(ctx, `
			INSERT INTO policy_snapshots (
				policy_version_id, payload, payload_checksum,
				signature_algorithm, signing_key_id, signature, signed_at
			)
			VALUES ($1::uuid, $2, $3, 'ed25519', 'test-key-1', $4, now())
			RETURNING id::text`,
			versionID,
			[]byte(`{"policy_key":"test.policy","version":1,"expression":"false"}`),
			[]byte("snapshot-checksum"),
			[]byte("test-signature")).Scan(&snapshotID)
	})
	if err != nil {
		t.Fatalf("create signed active policy version: %v", err)
	}

	_, err = pool.Exec(ctx, `
		UPDATE policy.policy_versions SET expression = 'changed' WHERE id = $1::uuid`, versionID)
	requirePgCode(t, err, "55000")
	_, err = pool.Exec(ctx, `
		UPDATE policy.policy_snapshots SET payload = $1 WHERE id = $2::uuid`, []byte("changed"), snapshotID)
	requirePgCode(t, err, "55000")
	_, err = pool.Exec(ctx, `
		DELETE FROM policy.policy_snapshots WHERE id = $1::uuid`, snapshotID)
	requirePgCode(t, err, "55000")

	var draftVersionID string
	err = database.WithModuleTx(ctx, pool, database.Policy, func(tx *database.ModuleTx) error {
		var draftPolicyID string
		if err := tx.QueryRow(ctx, `
			INSERT INTO policies (policy_key, name, status)
			VALUES ('test.policy.draft', 'Draft policy', 'DRAFT')
			RETURNING id::text`).Scan(&draftPolicyID); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `
			INSERT INTO policy_versions (
				policy_id, version, expression, input_schema_version, checksum, status
			)
			VALUES ($1::uuid, 1, 'true', 'v1', $2, 'DRAFT')
			RETURNING id::text`, draftPolicyID, []byte("draft-signed-checksum")).Scan(&draftVersionID); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `
			INSERT INTO policy_snapshots (
				policy_version_id, payload, payload_checksum,
				signature_algorithm, signing_key_id, signature, signed_at
			)
			VALUES ($1::uuid, $2, $3, 'ed25519', 'test-key-1', $4, now())`,
			draftVersionID,
			[]byte(`{"draft":true}`),
			[]byte("draft-payload-checksum"),
			[]byte("draft-signature"))
		return err
	})
	if err != nil {
		t.Fatalf("create signed draft policy version: %v", err)
	}
	err = database.WithModuleTx(ctx, pool, database.Policy, func(tx *database.ModuleTx) error {
		_, err := tx.Exec(ctx, `
			UPDATE policy_versions SET expression = 'changed' WHERE id = $1::uuid`, draftVersionID)
		return err
	})
	requirePgCode(t, err, "55000")

	err = database.WithModuleTx(ctx, pool, database.Policy, func(tx *database.ModuleTx) error {
		_, err := tx.Exec(ctx, `
			INSERT INTO eval_traces (policy_key, policy_version, reason_code, input_digest, snapshot_id)
			VALUES ('test.policy', 1, 'TEST_DECISION', $1, $2::uuid)`,
			[]byte("input-digest"), snapshotID)
		return err
	})
	if err != nil {
		t.Fatalf("insert signed evaluation trace: %v", err)
	}
	err = database.WithModuleTx(ctx, pool, database.Policy, func(tx *database.ModuleTx) error {
		_, err := tx.Exec(ctx, `
			INSERT INTO eval_traces (policy_key, policy_version, reason_code, input_digest)
			VALUES ('test.policy', 1, 'TEST_DECISION', $1)`, []byte("input-digest"))
		return err
	})
	requirePgCode(t, err, "23502")
	_, err = pool.Exec(ctx, `
		UPDATE policy.eval_traces SET reason_code = 'CHANGED' WHERE snapshot_id = $1::uuid`, snapshotID)
	requirePgCode(t, err, "55000")

	err = database.WithModuleTx(ctx, pool, database.Policy, func(tx *database.ModuleTx) error {
		var missingPolicyID string
		if err := tx.QueryRow(ctx, `
			INSERT INTO policies (policy_key, name, status)
			VALUES ('test.policy.unsigned', 'Unsigned policy', 'ACTIVE')
			RETURNING id::text`).Scan(&missingPolicyID); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `
			INSERT INTO policy_versions (
				policy_id, version, expression, input_schema_version, checksum, status
			)
			VALUES ($1::uuid, 1, 'true', 'v1', $2, 'ACTIVE')`,
			missingPolicyID, []byte("unsigned-checksum"))
		return err
	})
	requirePgCode(t, err, "23514")

	_, err = pool.Exec(ctx, `
		UPDATE policy.signing_keys SET public_key = $1 WHERE id = 'test-key-1'`, []byte("changed-key"))
	requirePgCode(t, err, "55000")

	err = database.WithModuleTx(ctx, pool, database.Policy, func(tx *database.ModuleTx) error {
		_, err := tx.Exec(ctx, `
			UPDATE signing_keys
			SET status = 'RETIRED', retired_at = now()
			WHERE id = 'test-key-1'`)
		return err
	})
	if err != nil {
		t.Fatalf("retire signing key: %v", err)
	}
	_, err = pool.Exec(ctx, `
		UPDATE policy.signing_keys
		SET status = 'ACTIVE', retired_at = NULL
		WHERE id = 'test-key-1'`)
	requirePgCode(t, err, "55000")
}

func checkPolicyBindings(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	t.Helper()

	var versionID string
	err := database.WithModuleTx(ctx, pool, database.Policy, func(tx *database.ModuleTx) error {
		var policyID string
		if err := tx.QueryRow(ctx, `
			INSERT INTO policies (policy_key, name, status)
			VALUES ('test.binding.policy', 'Binding policy', 'ACTIVE')
			RETURNING id::text`).Scan(&policyID); err != nil {
			return err
		}
		return tx.QueryRow(ctx, `
			INSERT INTO policy_versions (
				policy_id, version, expression, input_schema_version, checksum, status
			)
			VALUES ($1::uuid, 1, 'true', 'v1', $2, 'DRAFT')
			RETURNING id::text`, policyID, []byte("binding-checksum")).Scan(&versionID)
	})
	if err != nil {
		t.Fatalf("create policy version for binding: %v", err)
	}

	const poolID = "11111111-1111-1111-1111-111111111111"
	err = database.WithModuleTx(ctx, pool, database.Policy, func(tx *database.ModuleTx) error {
		if _, err := tx.Exec(ctx, `
			INSERT INTO policy_bindings (pool_id, operation, policy_version_id, bound_by)
			VALUES ($1::uuid, 'ALLOCATION', $2::uuid, 'admin-1')`, poolID, versionID); err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		t.Fatalf("insert policy binding: %v", err)
	}

	err = database.WithModuleTx(ctx, pool, database.Policy, func(tx *database.ModuleTx) error {
		_, err := tx.Exec(ctx, `
			UPDATE policy_bindings
			SET bound_by = 'admin-2', updated_at = now()
			WHERE pool_id = $1::uuid AND operation = 'ALLOCATION'`, poolID)
		return err
	})
	if err != nil {
		t.Fatalf("rebind policy binding: %v", err)
	}

	err = database.WithModuleTx(ctx, pool, database.Policy, func(tx *database.ModuleTx) error {
		_, err := tx.Exec(ctx, `
			UPDATE policy_bindings SET operation = 'TRANSFER'
			WHERE pool_id = $1::uuid AND operation = 'ALLOCATION'`, poolID)
		return err
	})
	requirePgCode(t, err, "55000")

	err = database.WithModuleTx(ctx, pool, database.Policy, func(tx *database.ModuleTx) error {
		_, err := tx.Exec(ctx, `
			INSERT INTO policy_bindings (pool_id, operation, policy_version_id, bound_by)
			VALUES ($1::uuid, 'UNKNOWN', $2::uuid, 'admin-1')`, poolID, versionID)
		return err
	})
	requirePgCode(t, err, "23514")

	err = database.WithModuleTx(ctx, pool, database.Policy, func(tx *database.ModuleTx) error {
		_, err := tx.Exec(ctx, `
			DELETE FROM policy_bindings
			WHERE pool_id = $1::uuid AND operation = 'ALLOCATION'`, poolID)
		return err
	})
	requirePgCode(t, err, "42501")
}

func checkRuntimeLeases(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	t.Helper()

	err := database.WithModuleTx(ctx, pool, database.Runtime, func(tx *database.ModuleTx) error {
		if _, err := tx.Exec(ctx, `
			INSERT INTO outbox_events (aggregate_type, aggregate_id, event_type, dedupe_key)
			VALUES ('quota', $1::uuid, 'LeaseTest', 'lease-test-outbox')`,
			"00000000-0000-0000-0000-000000000201"); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			UPDATE outbox_events
			SET claimed_by = 'worker-1',
			    claimed_until = now() + interval '1 minute',
			    last_attempt_at = now()
			WHERE dedupe_key = 'lease-test-outbox'`); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `
			INSERT INTO leases (lease_key, owner, expires_at, updated_at)
			VALUES ('outbox-scan', 'worker-1', now() + interval '30 seconds', now())`)
		return err
	})
	if err != nil {
		t.Fatalf("claim outbox event and create lease: %v", err)
	}

	err = database.WithModuleTx(ctx, pool, database.Runtime, func(tx *database.ModuleTx) error {
		_, err := tx.Exec(ctx, `
			UPDATE outbox_events
			SET status = 'PUBLISHED',
			    published_at = now(),
			    claimed_by = NULL,
			    claimed_until = NULL
			WHERE dedupe_key = 'lease-test-outbox'`)
		return err
	})
	if err != nil {
		t.Fatalf("release outbox claim: %v", err)
	}

	err = database.WithModuleTx(ctx, pool, database.Runtime, func(tx *database.ModuleTx) error {
		_, err := tx.Exec(ctx, `
			UPDATE leases
			SET owner = 'worker-2',
			    expires_at = now() + interval '45 seconds',
			    updated_at = now()
			WHERE lease_key = 'outbox-scan'`)
		return err
	})
	if err != nil {
		t.Fatalf("take over runtime lease: %v", err)
	}

	var outboxStateOK bool
	if err := pool.QueryRow(ctx, `
		SELECT status = 'PUBLISHED'
		   AND claimed_by IS NULL
		   AND claimed_until IS NULL
		   AND last_attempt_at IS NOT NULL
		FROM runtime.outbox_events
		WHERE dedupe_key = 'lease-test-outbox'`).Scan(&outboxStateOK); err != nil {
		t.Fatalf("query leased outbox event: %v", err)
	}
	if !outboxStateOK {
		t.Error("outbox event is not published with cleared claim fields")
	}

	var leaseOwner string
	var leaseActive bool
	if err := pool.QueryRow(ctx, `
		SELECT owner, expires_at > now()
		FROM runtime.leases
		WHERE lease_key = 'outbox-scan'`).Scan(&leaseOwner, &leaseActive); err != nil {
		t.Fatalf("query runtime lease: %v", err)
	}
	if leaseOwner != "worker-2" || !leaseActive {
		t.Errorf("lease owner/active = %q/%v, want worker-2/true", leaseOwner, leaseActive)
	}

	err = database.WithModuleTx(ctx, pool, database.Runtime, func(tx *database.ModuleTx) error {
		_, err := tx.Exec(ctx, `
			INSERT INTO outbox_events (aggregate_type, aggregate_id, event_type, dedupe_key, claimed_by)
			VALUES ('quota', $1::uuid, 'BadClaim', 'lease-bad-claim', 'worker-1')`,
			"00000000-0000-0000-0000-000000000202")
		return err
	})
	requirePgCode(t, err, "23514")
}

func checkRuntimeWrites(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	t.Helper()

	err := database.WithModuleTx(ctx, pool, database.Runtime, func(tx *database.ModuleTx) error {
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
