package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ugurkorkmaz/tranche/internal/api"
	"github.com/ugurkorkmaz/tranche/internal/database"
	"github.com/ugurkorkmaz/tranche/internal/ledger"
	"github.com/ugurkorkmaz/tranche/internal/policy"
	"github.com/ugurkorkmaz/tranche/internal/simulator"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "tranche:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) < 1 {
		return fmt.Errorf("usage: tranche <migrate|serve|simulate|verify-ledger|verify-snapshots>")
	}
	switch args[0] {
	case "migrate":
		if len(args) != 1 {
			return fmt.Errorf("usage: tranche migrate")
		}
		return runMigrate()
	case "serve":
		if len(args) != 1 {
			return fmt.Errorf("usage: tranche serve")
		}
		return runServe()
	case "simulate":
		return runSimulate(args[1:])
	case "verify-ledger":
		return runVerifyLedger(args[1:])
	case "verify-snapshots":
		return runVerifySnapshots(args[1:])
	default:
		return fmt.Errorf("usage: tranche <migrate|serve|simulate|verify-ledger|verify-snapshots>")
	}
}

func runMigrate() error {
	dsn := os.Getenv("TRANCHE_MIGRATION_DATABASE_URL")
	if dsn == "" {
		return fmt.Errorf("TRANCHE_MIGRATION_DATABASE_URL is required")
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		return fmt.Errorf("connect: %w", err)
	}
	defer pool.Close()

	if err := pool.Ping(ctx); err != nil {
		return fmt.Errorf("ping database: %w", err)
	}

	results, err := database.Migrate(ctx, pool)
	if err != nil {
		return err
	}
	if len(results) == 0 {
		fmt.Println("database is up to date")
		return nil
	}
	for _, result := range results {
		fmt.Println(result.String())
	}
	return nil
}

func runServe() error {
	cfg, err := api.ConfigFromEnv()
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	db, err := pgxpool.New(ctx, cfg.DatabaseURL)
	if err != nil {
		return fmt.Errorf("connect: %w", err)
	}
	defer db.Close()
	if err := db.Ping(ctx); err != nil {
		return fmt.Errorf("ping database: %w", err)
	}

	server, err := api.NewServer(cfg, db)
	if err != nil {
		return err
	}
	if err := server.Start(); err != nil {
		return err
	}
	fmt.Printf(
		"tranche: grpc %s http %s auth_mode=%s demo_mode=%v\n",
		server.GRPCAddr(), server.HTTPAddr(), cfg.AuthMode, cfg.DemoMode,
	)

	var serveErr error
	select {
	case <-ctx.Done():
	case serveErr = <-server.Errors():
	}
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	shutdownErr := server.Shutdown(shutdownCtx)
	if serveErr != nil {
		return serveErr
	}
	return shutdownErr
}

func runSimulate(args []string) error {
	flags := flag.NewFlagSet("simulate", flag.ContinueOnError)
	scenario := flags.String("scenario", simulator.ScenarioBaseline, "scenario name: baseline, delay_wave, early_exit, transfer_revision, stress")
	seed := flags.Int64("seed", 1, "deterministic seed")
	periods := flags.Int("periods", 6, "number of periods to close")
	participants := flags.Int("participants", 6, "number of synthetic participants")
	name := flags.String("name", "", "simulation run name")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return fmt.Errorf("simulate: unexpected arguments: %v", flags.Args())
	}
	dsn, err := simulator.DatabaseURLFromEnv(os.Getenv)
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	db, err := pgxpool.New(ctx, dsn)
	if err != nil {
		return fmt.Errorf("connect simulation database: %w", err)
	}
	defer db.Close()
	if err := db.Ping(ctx); err != nil {
		return fmt.Errorf("ping simulation database: %w", err)
	}
	applied, err := database.Migrate(ctx, db)
	if err != nil {
		return fmt.Errorf("migrate simulation database: %w", err)
	}
	if len(applied) > 0 {
		fmt.Fprintf(os.Stderr, "tranche: applied %d migrations to simulation database\n", len(applied))
	}
	report, err := simulator.Run(ctx, db, simulator.Options{
		Scenario:     *scenario,
		Seed:         *seed,
		Periods:      int32(*periods),
		Participants: *participants,
		Name:         *name,
	})
	if err != nil {
		return err
	}
	output, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		return fmt.Errorf("encode simulation report: %w", err)
	}
	fmt.Println(string(output))
	return nil
}

func opsDatabaseURL(flagValue string) (string, error) {
	if strings.TrimSpace(flagValue) != "" {
		return strings.TrimSpace(flagValue), nil
	}
	dsn := strings.TrimSpace(os.Getenv("TRANCHE_DATABASE_URL"))
	if dsn == "" {
		return "", fmt.Errorf("database URL is required: set TRANCHE_DATABASE_URL or -database-url")
	}
	return dsn, nil
}

func openOpsDatabase(ctx context.Context, dsn string) (*pgxpool.Pool, error) {
	db, err := pgxpool.New(ctx, dsn)
	if err != nil {
		return nil, fmt.Errorf("connect database: %w", err)
	}
	if err := db.Ping(ctx); err != nil {
		db.Close()
		return nil, fmt.Errorf("ping database: %w", err)
	}
	return db, nil
}

func runVerifyLedger(args []string) error {
	flags := flag.NewFlagSet("verify-ledger", flag.ContinueOnError)
	databaseURL := flags.String("database-url", "", "PostgreSQL URL (defaults to TRANCHE_DATABASE_URL)")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return fmt.Errorf("verify-ledger: unexpected arguments: %v", flags.Args())
	}
	dsn, err := opsDatabaseURL(*databaseURL)
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	db, err := openOpsDatabase(ctx, dsn)
	if err != nil {
		return err
	}
	defer db.Close()
	var reports []ledger.ReconciliationReport
	var checkErr error
	if err := database.WithTx(ctx, db, func(tx *database.Tx) error {
		reports, checkErr = ledger.ReconcileAll(ctx, tx)
		return nil
	}); err != nil {
		return err
	}
	balanced := checkErr == nil
	for _, report := range reports {
		if !report.Balanced {
			balanced = false
		}
	}
	output, err := json.MarshalIndent(struct {
		Balanced bool                          `json:"balanced"`
		Reports  []ledger.ReconciliationReport `json:"reports"`
	}{Balanced: balanced, Reports: reports}, "", "  ")
	if err != nil {
		return fmt.Errorf("encode ledger check report: %w", err)
	}
	fmt.Println(string(output))
	if checkErr != nil {
		return checkErr
	}
	return nil
}

func runVerifySnapshots(args []string) error {
	flags := flag.NewFlagSet("verify-snapshots", flag.ContinueOnError)
	databaseURL := flags.String("database-url", "", "PostgreSQL URL (defaults to TRANCHE_DATABASE_URL)")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return fmt.Errorf("verify-snapshots: unexpected arguments: %v", flags.Args())
	}
	dsn, err := opsDatabaseURL(*databaseURL)
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	db, err := openOpsDatabase(ctx, dsn)
	if err != nil {
		return err
	}
	defer db.Close()
	var report policy.SnapshotVerificationReport
	var checkErr error
	if err := database.WithTx(ctx, db, func(tx *database.Tx) error {
		report, checkErr = policy.VerifySnapshots(ctx, tx)
		return nil
	}); err != nil {
		return err
	}
	output, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		return fmt.Errorf("encode snapshot verification report: %w", err)
	}
	fmt.Println(string(output))
	if checkErr != nil {
		return checkErr
	}
	return nil
}
