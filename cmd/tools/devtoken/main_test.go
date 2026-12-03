package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestDevTokenValidationAndSecretRedaction(t *testing.T) {
	const (
		dbSecret  = "RuntimeDBPass_998877"
		jwtSecret = "0123456789abcdef0123456789abcdef-ultra-secret"
	)

	baseEnv := func() map[string]string {
		return map[string]string{
			"APP_DATABASE_DSN": "postgres://app_runtime:" + dbSecret + "@127.0.0.1:1/hexagonal?sslmode=disable&connect_timeout=1",
			"APP_JWT_ISSUER":   "go-foundry",
			"APP_JWT_AUDIENCE": "go-foundry-api",
			"APP_JWT_SECRET":   jwtSecret,
		}
	}

	t.Run("requires either name+email or user-id", func(t *testing.T) {
		var stdout, stderr bytes.Buffer
		env := baseEnv()
		code := run(t.Context(), nil, mapLookup(env), &stdout, &stderr)
		if code != 2 {
			t.Fatalf("code = %d, want 2; stderr=%q", code, stderr.String())
		}
		assertNoLeak(t, stdout.String()+stderr.String(), dbSecret, jwtSecret)
	})

	t.Run("rejects mutually exclusive user-id and email", func(t *testing.T) {
		var stdout, stderr bytes.Buffer
		env := baseEnv()
		code := run(
			t.Context(),
			[]string{"-user-id=u-1", "-name=Ada", "-email=ada@example.com"},
			mapLookup(env),
			&stdout,
			&stderr,
		)
		if code != 2 {
			t.Fatalf("code = %d, want 2", code)
		}
		assertNoLeak(t, stdout.String()+stderr.String(), dbSecret, jwtSecret)
	})

	t.Run("rejects non-local database host", func(t *testing.T) {
		var stdout, stderr bytes.Buffer
		env := baseEnv()
		env["APP_DATABASE_DSN"] = "postgres://app_runtime:" + dbSecret + "@prod-db.example.com:5432/hexagonal?sslmode=disable"
		code := run(
			t.Context(),
			[]string{"-user-id=u-1"},
			mapLookup(env),
			&stdout,
			&stderr,
		)
		if code != 1 {
			t.Fatalf("code = %d, want 1; stderr=%q", code, stderr.String())
		}
		if !strings.Contains(stderr.String(), "local development only") {
			t.Fatalf("stderr = %q, want local development only message", stderr.String())
		}
		assertNoLeak(t, stdout.String()+stderr.String(), dbSecret, jwtSecret)
	})

	t.Run("redacts secrets on unreachable database", func(t *testing.T) {
		var stdout, stderr bytes.Buffer
		env := baseEnv()
		code := run(
			t.Context(),
			[]string{"-user-id=u-1", "-print-token", "-timeout=2s"},
			mapLookup(env),
			&stdout,
			&stderr,
		)
		if code != 1 {
			t.Fatalf("code = %d, want 1", code)
		}
		if stdout.Len() != 0 {
			t.Fatalf("stdout = %q, want empty stdout on failure", stdout.String())
		}
		assertNoLeak(t, stdout.String()+stderr.String(), dbSecret, jwtSecret)
	})
}

func mapLookup(m map[string]string) func(string) (string, bool) {
	return func(k string) (string, bool) {
		v, ok := m[k]
		return v, ok
	}
}

func assertNoLeak(t *testing.T, output string, secrets ...string) {
	t.Helper()
	for _, s := range secrets {
		if strings.Contains(output, s) {
			t.Fatalf("output leaked secret %q in %q", s, output)
		}
	}
}
