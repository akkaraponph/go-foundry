package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestDBSetupCLIValidationAndRedaction(t *testing.T) {
	const (
		adminPass = "AdminPass_Secret99"
		migPass   = "MigPass_Secret99"
		runPass   = "RunPass_Secret99"
	)

	env := map[string]string{
		adminDSNEnv:     "postgres://hexagonal:" + adminPass + "@10.20.30.40:5432/hexagonal?sslmode=disable",
		migrationDSNEnv: "postgres://app_migrator:" + migPass + "@10.20.30.40:5432/hexagonal?sslmode=disable",
		runtimeDSNEnv:   "postgres://app_runtime:" + runPass + "@10.20.30.40:5432/hexagonal?sslmode=disable",
	}

	var stdout, stderr bytes.Buffer
	code := run(
		t.Context(),
		nil,
		func(k string) (string, bool) {
			v, ok := env[k]
			return v, ok
		},
		&stdout,
		&stderr,
	)
	if code != 1 {
		t.Fatalf("code = %d, want 1", code)
	}
	if !strings.Contains(stderr.String(), "local development only") {
		t.Fatalf("stderr = %q, want local development only message", stderr.String())
	}
	for _, s := range []string{adminPass, migPass, runPass} {
		if strings.Contains(stdout.String(), s) || strings.Contains(stderr.String(), s) {
			t.Fatalf("output leaked secret %q", s)
		}
	}
}
