// Command devtoken is a LOCAL-DEVELOPMENT-ONLY helper that provisions a local
// global user via bootstrap.NewApp (or verifies an existing user by ID) and,
// only when -print-token is explicitly supplied, writes a short-lived signed
// bearer JWT to stdout.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"go-foundry/internal/adapters/bootstrap"
	coreports "go-foundry/internal/modules/core/ports"
	"go-foundry/internal/platform/database"
	"go-foundry/internal/shared/configs"
	"go-foundry/pkg/jwt"

	"github.com/jackc/pgx/v5/pgconn"
)

const (
	defaultTimeout  = 15 * time.Second
	defaultTokenTTL = 15 * time.Minute
	maxDevTokenTTL  = 24 * time.Hour
)

func main() {
	if err := configs.LoadProcessDotEnv(); err != nil {
		fmt.Fprintf(os.Stderr, "devtoken: %s\n", database.RedactSecrets(err.Error()))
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
	fs := flag.NewFlagSet("devtoken", flag.ContinueOnError)
	fs.SetOutput(io.Discard)

	name := fs.String("name", "", "display name for creating a new local user (requires -email)")
	email := fs.String("email", "", "email address for creating a new local user (requires -name)")
	userID := fs.String("user-id", "", "existing user ID to verify and issue a token for (mutually exclusive with -name/-email)")
	printToken := fs.Bool("print-token", false, "explicitly write a short-lived signed JWT to stdout")
	ttlFlag := fs.Duration("ttl", 0, "optional short-lived JWT lifetime (defaults to APP_JWT_TTL capped at 15m, max 24h)")
	timeout := fs.Duration("timeout", defaultTimeout, "maximum runtime for database lookup/creation")
	help := fs.Bool("help", false, "print usage")

	dsn, _ := lookupEnv("APP_DATABASE_DSN")
	jwtSecret, _ := lookupEnv("APP_JWT_SECRET")
	secrets := []string{dsn, jwtSecret}

	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			printUsage(stdout)
			return 0
		}
		fmt.Fprintf(stderr, "devtoken: invalid arguments: %s\n", database.RedactSecrets(err.Error(), secrets...))
		return 2
	}
	if *help {
		printUsage(stdout)
		return 0
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(stderr, "devtoken: unexpected positional argument %q\n", fs.Arg(0))
		return 2
	}
	if *timeout <= 0 {
		fmt.Fprintln(stderr, "devtoken: -timeout must be positive")
		return 2
	}

	creating := strings.TrimSpace(*name) != "" || strings.TrimSpace(*email) != ""
	byID := strings.TrimSpace(*userID) != ""
	switch {
	case creating && byID:
		fmt.Fprintln(stderr, "devtoken: -user-id cannot be combined with -name or -email")
		return 2
	case !creating && !byID:
		fmt.Fprintln(stderr, "devtoken: specify either (-name and -email) to create a local user or -user-id for an existing user")
		return 2
	case creating && (strings.TrimSpace(*name) == "" || strings.TrimSpace(*email) == ""):
		fmt.Fprintln(stderr, "devtoken: both -name and -email are required when creating a local user")
		return 2
	}

	cfg, tokenTTL, err := loadLocalConfig(lookupEnv, *ttlFlag, secrets)
	if err != nil {
		fmt.Fprintf(stderr, "devtoken: %s\n", database.RedactSecrets(err.Error(), secrets...))
		return 1
	}

	var mgr *jwt.Manager
	if *printToken {
		mgr, err = jwt.New([]byte(cfg.JWT.Secret), cfg.JWT.Issuer, cfg.JWT.Audience, tokenTTL)
		if err != nil {
			fmt.Fprintf(stderr, "devtoken: JWT setup failed: %s\n", database.RedactSecrets(err.Error(), secrets...))
			return 1
		}
	}

	runCtx, cancel := context.WithTimeout(ctx, *timeout)
	defer cancel()

	silentLogger := slog.New(slog.NewTextHandler(io.Discard, nil))
	app, err := bootstrap.NewApp(runCtx, cfg, silentLogger)
	if err != nil {
		fmt.Fprintf(stderr, "devtoken: application bootstrap failed: %s\n", database.RedactSecrets(err.Error(), secrets...))
		return 1
	}
	defer func() {
		if closeErr := app.Close(); closeErr != nil {
			fmt.Fprintf(stderr, "devtoken: close app: %s\n", database.RedactSecrets(closeErr.Error(), secrets...))
		}
	}()

	var resolvedID, resolvedEmail string
	if creating {
		user, createErr := app.Users.CreateUser(runCtx, coreports.CreateUserInput{
			Name:  *name,
			Email: *email,
		}).Get()
		if createErr != nil {
			if errors.Is(createErr, coreports.ErrEmailTaken) {
				fmt.Fprintf(
					stderr,
					"devtoken: email %q is already registered; pass -user-id <existing-user-id> -print-token to mint a fresh token for an existing user\n",
					strings.TrimSpace(*email),
				)
				return 1
			}
			fmt.Fprintf(stderr, "devtoken: create user failed: %s\n", database.RedactSecrets(createErr.Error(), secrets...))
			return 1
		}
		resolvedID = user.ID
		resolvedEmail = user.Email
	} else {
		user, getErr := app.Users.GetUserByID(runCtx, *userID).Get()
		if getErr != nil {
			fmt.Fprintf(stderr, "devtoken: lookup user failed: %s\n", database.RedactSecrets(getErr.Error(), secrets...))
			return 1
		}
		resolvedID = user.ID
		resolvedEmail = user.Email
	}

	if !*printToken {
		fmt.Fprintf(
			stdout,
			"user_id=%s email=%s (pass -print-token to write a short-lived bearer token to stdout)\n",
			resolvedID,
			resolvedEmail,
		)
		return 0
	}

	tok, err := mgr.Issue(resolvedID)
	if err != nil {
		fmt.Fprintf(stderr, "devtoken: issue token failed: %s\n", database.RedactSecrets(err.Error(), secrets...))
		return 1
	}
	fmt.Fprintf(stderr, "devtoken: issued token for user_id=%s ttl=%s\n", resolvedID, tokenTTL)
	fmt.Fprintln(stdout, tok)
	return 0
}

func loadLocalConfig(
	lookupEnv func(string) (string, bool),
	ttlOverride time.Duration,
	secrets []string,
) (configs.Config, time.Duration, error) {
	dsn, _ := lookupEnv("APP_DATABASE_DSN")
	if strings.TrimSpace(dsn) == "" {
		return configs.Config{}, 0, errors.New("CRITICAL CONFIGURATION ERROR: APP_DATABASE_DSN is required")
	}
	pgCfg, err := pgconn.ParseConfig(strings.TrimSpace(dsn))
	if err != nil {
		return configs.Config{}, 0, fmt.Errorf("parse APP_DATABASE_DSN: %s", database.RedactSecrets(err.Error(), secrets...))
	}
	if !isLoopbackHost(pgCfg.Host) {
		return configs.Config{}, 0, fmt.Errorf(
			"APP_DATABASE_DSN targets %q: devtoken is for local development only (allowed hosts: 127.0.0.1, ::1, localhost)",
			pgCfg.Host,
		)
	}

	issuer, _ := lookupEnv("APP_JWT_ISSUER")
	if issuer == "" || strings.TrimSpace(issuer) != issuer {
		return configs.Config{}, 0, errors.New("CRITICAL CONFIGURATION ERROR: APP_JWT_ISSUER is required")
	}
	audience, _ := lookupEnv("APP_JWT_AUDIENCE")
	if audience == "" || strings.TrimSpace(audience) != audience {
		return configs.Config{}, 0, errors.New("CRITICAL CONFIGURATION ERROR: APP_JWT_AUDIENCE is required")
	}
	secret, _ := lookupEnv("APP_JWT_SECRET")
	if len(secret) < 32 {
		return configs.Config{}, 0, errors.New("CRITICAL CONFIGURATION ERROR: APP_JWT_SECRET must contain at least 32 bytes")
	}

	ttl := defaultTokenTTL
	if rawTTL, ok := lookupEnv("APP_JWT_TTL"); ok && strings.TrimSpace(rawTTL) != "" {
		parsed, parseErr := time.ParseDuration(strings.TrimSpace(rawTTL))
		if parseErr != nil {
			return configs.Config{}, 0, fmt.Errorf("invalid APP_JWT_TTL: %w", parseErr)
		}
		if parsed < ttl {
			ttl = parsed
		}
	}
	if ttlOverride != 0 {
		ttl = ttlOverride
	}
	if ttl < time.Second || ttl > maxDevTokenTTL {
		return configs.Config{}, 0, fmt.Errorf("token ttl must be between 1s and %s for local smoke tokens", maxDevTokenTTL)
	}

	return configs.Config{
		RuntimeMode: configs.RuntimeModeTenant,
		HTTP:        configs.HTTP{Addr: ":3000"},
		Database: configs.Database{
			DSN:             dsn,
			MaxOpenConns:    4,
			MaxIdleConns:    2,
			ConnMaxLifetime: 5 * time.Minute,
			ConnMaxIdleTime: time.Minute,
		},
		JWT: configs.JWT{
			Issuer:   issuer,
			Audience: audience,
			Secret:   secret,
			TTL:      ttl,
		},
	}, ttl, nil
}

func isLoopbackHost(host string) bool {
	h := strings.TrimSpace(host)
	if strings.EqualFold(h, "localhost") {
		return true
	}
	ip := net.ParseIP(h)
	return ip != nil && ip.IsLoopback()
}

func printUsage(w io.Writer) {
	fmt.Fprintf(w, "Usage:\n")
	fmt.Fprintf(w, "  go run ./cmd/tools/devtoken -name \"Local Dev\" -email dev@example.com [-print-token] [-ttl=15m]\n")
	fmt.Fprintf(w, "  go run ./cmd/tools/devtoken -user-id <user-id> [-print-token] [-ttl=15m]\n\n")
	fmt.Fprintf(w, "Local development only. Uses APP_DATABASE_DSN, APP_JWT_ISSUER, APP_JWT_AUDIENCE, and APP_JWT_SECRET.\n")
	fmt.Fprintf(w, "Tokens are never written to files and are printed to stdout only when -print-token is set.\n")
}
