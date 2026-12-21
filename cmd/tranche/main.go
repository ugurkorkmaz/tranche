package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ugurkorkmaz/tranche/internal/database"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "tranche:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) != 1 || args[0] != "migrate" {
		return fmt.Errorf("usage: tranche migrate")
	}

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
