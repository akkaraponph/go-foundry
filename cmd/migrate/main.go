// Command migrate runs additive GORM AutoMigrate and forward-only Goose SQL
// migrations using the explicit MIGRATION_DATABASE_DSN environment variable.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"go-foundry/internal/platform/database"
	"go-foundry/internal/platform/database/migrations"
	"go-foundry/internal/shared/configs"
)

const (
	migrationDSNEnv = "MIGRATION_DATABASE_DSN"
	defaultTimeout  = 5 * time.Minute
)

func main() {
	if err := configs.LoadProcessDotEnv(); err != nil {
		fmt.Fprintf(os.Stderr, "migrate: %s\n", database.RedactSecrets(err.Error()))
		os.Exit(1)
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	os.Exit(run(ctx, os.Args[1:], os.LookupEnv, os.Stdout, os.Stderr))
}

func run(
	ctx context.Context,
	args []string,
	lookupEnv func(string) (string, bool),
	stdout io.Writer,
	stderr io.Writer,
) int {
	fs := flag.NewFlagSet("migrate", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	timeout := fs.Duration("timeout", defaultTimeout, "maximum total runtime for database migrations")
	help := fs.Bool("help", false, "print usage")

	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			printUsage(stdout)
			return 0
		}
		dsn, _ := lookupEnv(migrationDSNEnv)
		fmt.Fprintf(stderr, "migrate: invalid arguments: %s\n", database.RedactSecrets(err.Error(), dsn))
		return 2
	}
	if *help {
		printUsage(stdout)
		return 0
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(
			stderr,
			"migrate: unexpected argument %q (only forward migrations are supported; down/reset commands are disabled)\n",
			fs.Arg(0),
		)
		return 2
	}
	if *timeout <= 0 {
		fmt.Fprintln(stderr, "migrate: -timeout must be positive")
		return 2
	}

	dsn, ok := lookupEnv(migrationDSNEnv)
	if !ok || strings.TrimSpace(dsn) == "" {
		fmt.Fprintf(
			stderr,
			"migrate: CRITICAL CONFIGURATION ERROR: %s is required (supply schema-owner migration credentials; do not use APP_DATABASE_DSN)\n",
			migrationDSNEnv,
		)
		return 1
	}

	runCtx, cancel := context.WithTimeout(ctx, *timeout)
	defer cancel()

	db, err := database.Open(runCtx, database.PoolConfig{
		DSN:             dsn,
		MaxOpenConns:    4,
		MaxIdleConns:    2,
		ConnMaxLifetime: 5 * time.Minute,
		ConnMaxIdleTime: time.Minute,
	})
	if err != nil {
		fmt.Fprintf(stderr, "migrate: database connection failed: %s\n", database.RedactSecrets(err.Error(), dsn))
		return 1
	}
	sqlDB, err := db.DB()
	if err != nil {
		fmt.Fprintf(stderr, "migrate: database pool handle failed: %s\n", database.RedactSecrets(err.Error(), dsn))
		return 1
	}
	defer func() {
		if closeErr := sqlDB.Close(); closeErr != nil {
			fmt.Fprintf(stderr, "migrate: close database pool: %s\n", database.RedactSecrets(closeErr.Error(), dsn))
		}
	}()

	applied, err := migrations.Run(runCtx, db)
	if err != nil {
		fmt.Fprintf(stderr, "migrate: execution failed: %s\n", database.RedactSecrets(err.Error(), dsn))
		return 1
	}

	fmt.Fprintf(stdout, "migrations complete: applied %d goose migration(s)\n", len(applied))
	return 0
}

func printUsage(w io.Writer) {
	fmt.Fprintf(w, "Usage: go run ./cmd/migrate [-timeout=5m]\n\n")
	fmt.Fprintf(w, "Environment:\n")
	fmt.Fprintf(w, "  %s  Required PostgreSQL DSN for the schema-owning migration role.\n", migrationDSNEnv)
}
