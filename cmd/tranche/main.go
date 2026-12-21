package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ugurkorkmaz/tranche/internal/api"
	"github.com/ugurkorkmaz/tranche/internal/database"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "tranche:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) != 1 {
		return fmt.Errorf("usage: tranche <migrate|serve>")
	}
	switch args[0] {
	case "migrate":
		return runMigrate()
	case "serve":
		return runServe()
	default:
		return fmt.Errorf("usage: tranche <migrate|serve>")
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
