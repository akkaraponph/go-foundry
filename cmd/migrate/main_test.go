package main

import (
	"bytes"
	"context"
	"strings"
	"testing"
)

func TestRunRejectsMissingDSN(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := run(
		t.Context(),
		nil,
		func(string) (string, bool) { return "", false },
		&stdout,
		&stderr,
	)
	if code == 0 {
		t.Fatal("run succeeded without MIGRATION_DATABASE_DSN, want nonzero exit code")
	}
	if stdout.Len() != 0 {
		t.Fatalf("stdout = %q, want empty stdout on error", stdout.String())
	}
	if !strings.Contains(stderr.String(), "MIGRATION_DATABASE_DSN") {
		t.Fatalf("stderr = %q, want mention of MIGRATION_DATABASE_DSN", stderr.String())
	}
}

func TestRunRejectsDestructiveOrUnexpectedArguments(t *testing.T) {
	for _, args := range [][]string{
		{"down"},
		{"reset"},
		{"status"},
		{"--unknown-flag"},
	} {
		t.Run(strings.Join(args, "_"), func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			code := run(
				t.Context(),
				args,
				func(key string) (string, bool) {
					if key == "MIGRATION_DATABASE_DSN" {
						return "postgres://migrator:S3cretPass!@127.0.0.1:1/hexagonal?sslmode=disable", true
					}
					return "", false
				},
				&stdout,
				&stderr,
			)
			if code != 2 {
				t.Fatalf("run(%v) code = %d, want 2", args, code)
			}
			if strings.Contains(stderr.String(), "S3cretPass!") {
				t.Fatalf("stderr leaked secret: %q", stderr.String())
			}
		})
	}
}

func TestRunRedactsSecretsOnConnectionOrParseFailure(t *testing.T) {
	const secret = "UltraSecretMigrationPass#2026"
	dsns := []string{
		"postgres://migrator:" + secret + "@127.0.0.1:1/hexagonal?sslmode=disable&connect_timeout=1",
		"postgres://migrator:" + secret + "@127.0.0.1:5432/%zz",
		"host=127.0.0.1 port=1 user=migrator password=" + secret + " dbname=hexagonal sslmode=disable connect_timeout=1",
	}

	for _, dsn := range dsns {
		var stdout, stderr bytes.Buffer
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()

		code := run(
			ctx,
			[]string{"-timeout=2s"},
			func(key string) (string, bool) {
				if key == "MIGRATION_DATABASE_DSN" {
					return dsn, true
				}
				return "", false
			},
			&stdout,
			&stderr,
		)
		if code == 0 {
			t.Fatalf("run succeeded for unreachable/malformed DSN, want nonzero")
		}
		combined := stdout.String() + "\n" + stderr.String()
		if strings.Contains(combined, secret) || strings.Contains(combined, dsn) {
			t.Fatalf("output leaked DSN or secret: %q", combined)
		}
	}
}
