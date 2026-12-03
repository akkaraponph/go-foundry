// Command dbsetup is a LOCAL-DEVELOPMENT-ONLY bootstrap tool that provisions
// distinct non-superuser migrator and runtime PostgreSQL roles, runs forward
// migrations as migrator, applies least-privilege runtime grants, and verifies
// non-owner RLS readiness without dropping or rotating existing local data.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"
	"time"

	"go-foundry/internal/platform/database"
	"go-foundry/internal/platform/database/localbootstrap"
	"go-foundry/internal/shared/configs"
)

const (
	adminDSNEnv     = "LOCAL_DB_ADMIN_DSN"
	migrationDSNEnv = "MIGRATION_DATABASE_DSN"
	runtimeDSNEnv   = "APP_DATABASE_DSN"
	replDSNEnv      = "CDC_REPLICATION_DSN"
	defaultTimeout  = 5 * time.Minute
)

func main() {
	if err := configs.LoadProcessDotEnv(); err != nil {
		fmt.Fprintf(os.Stderr, "dbsetup: %s\n", database.RedactSecrets(err.Error()))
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
	fs := flag.NewFlagSet("dbsetup", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	timeout := fs.Duration("timeout", defaultTimeout, "maximum total runtime for local database bootstrap")
	help := fs.Bool("help", false, "print usage")

	adminDSN, _ := lookupEnv(adminDSNEnv)
	migDSN, _ := lookupEnv(migrationDSNEnv)
	runDSN, _ := lookupEnv(runtimeDSNEnv)
	replDSN, _ := lookupEnv(replDSNEnv)
	secrets := []string{adminDSN, migDSN, runDSN, replDSN}

	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			printUsage(stdout)
			return 0
		}
		fmt.Fprintf(stderr, "dbsetup: invalid arguments: %s\n", database.RedactSecrets(err.Error(), secrets...))
		return 2
	}
	if *help {
		printUsage(stdout)
		return 0
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(stderr, "dbsetup: unexpected positional argument %q\n", fs.Arg(0))
		return 2
	}
	if *timeout <= 0 {
		fmt.Fprintln(stderr, "dbsetup: -timeout must be positive")
		return 2
	}

	runCtx, cancel := context.WithTimeout(ctx, *timeout)
	defer cancel()

	res, err := localbootstrap.Run(runCtx, localbootstrap.Config{
		AdminDSN:       adminDSN,
		MigratorDSN:    migDSN,
		RuntimeDSN:     runDSN,
		ReplicationDSN: replDSN,
	})
	if err != nil {
		fmt.Fprintf(stderr, "dbsetup: %s\n", database.RedactSecrets(err.Error(), secrets...))
		return 1
	}

	fmt.Fprintf(
		stdout,
		"local database bootstrap complete (local-dev only): db=%s migrator=%s (created=%t) runtime=%s (created=%t) cdc_replication=%s (created=%t) applied_goose_migrations=%d\n",
		res.Database,
		res.MigratorRole,
		res.CreatedMigratorRole,
		res.RuntimeRole,
		res.CreatedRuntimeRole,
		roleNameOrDisabled(res.ReplicationRole),
		res.CreatedReplicationRole,
		res.AppliedMigrations,
	)
	return 0
}

func printUsage(w io.Writer) {
	fmt.Fprintf(w, "Usage: go run ./cmd/tools/dbsetup [-timeout=5m]\n\n")
	fmt.Fprintf(w, "Local development only. Provisions separate migrator and runtime roles,\n")
	fmt.Fprintf(w, "applies forward schema migrations as migrator, and verifies runtime RLS readiness.\n\n")
	fmt.Fprintf(w, "Required environment:\n")
	fmt.Fprintf(w, "  %s      Local PostgreSQL admin DSN (loopback only)\n", adminDSNEnv)
	fmt.Fprintf(w, "  %s  Local PostgreSQL schema-owner migration role DSN\n", migrationDSNEnv)
	fmt.Fprintf(w, "  %s        Local PostgreSQL non-owner runtime role DSN\n", runtimeDSNEnv)
	fmt.Fprintf(w, "  %s  Optional CDC role DSN (REPLICATION, CONNECT, private pgstream schema)\n", replDSNEnv)
}

func roleNameOrDisabled(name string) string {
	if name == "" {
		return "disabled"
	}
	return name
}
