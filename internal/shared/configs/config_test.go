package configs

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// setRequiredEnv provides the PostgreSQL and JWT settings every configuration needs.
func setRequiredEnv(t *testing.T) {
	t.Helper()
	t.Setenv("APP_RUNTIME_MODE", "")
	t.Setenv("APP_DATABASE_DSN", "postgres://user:pass@127.0.0.1:5432/db?sslmode=disable")
	t.Setenv("APP_JWT_ISSUER", "hexagonal-issuer")
	t.Setenv("APP_JWT_AUDIENCE", "hexagonal-api")
	t.Setenv("APP_JWT_SECRET", "0123456789abcdef0123456789abcdef")
}

func TestLoadPrecedence(t *testing.T) {
	t.Chdir(t.TempDir())
	setRequiredEnv(t)
	t.Setenv("APP_CONFIG_FILE", "")
	t.Setenv("APP_HTTP_ADDR", "")
	t.Setenv("HTTP_ADDR", "")

	cfg, err := Load()
	if err != nil || cfg.HTTP.Addr != ":3000" {
		t.Fatalf("default: %+v, %v", cfg, err)
	}
	if err := os.WriteFile("config.yaml", []byte("http:\n  addr: ':4000'\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err = Load()
	if err != nil || cfg.HTTP.Addr != ":4000" {
		t.Fatalf("file: %+v, %v", cfg, err)
	}
	t.Setenv("HTTP_ADDR", ":5000")
	cfg, err = Load()
	if err != nil || cfg.HTTP.Addr != ":5000" {
		t.Fatalf("legacy environment: %+v, %v", cfg, err)
	}
	t.Setenv("APP_HTTP_ADDR", ":6000")
	cfg, err = Load()
	if err != nil || cfg.HTTP.Addr != ":6000" {
		t.Fatalf("prefixed environment: %+v, %v", cfg, err)
	}
}

func TestLoadRejectsInvalidConfiguration(t *testing.T) {
	t.Chdir(t.TempDir())
	setRequiredEnv(t)
	t.Setenv("APP_HTTP_ADDR", "")
	t.Setenv("HTTP_ADDR", "")
	t.Setenv("APP_CONFIG_FILE", "")

	for _, contents := range []string{
		"http: [",
		"http:\n  addr: 'bad-address'\n",
		"http:\n  addr: ':70000'\n",
		"http:\n  addr: ':3000'\n  unknown: true\n",
	} {
		if err := os.WriteFile("config.yaml", []byte(contents), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := Load(); err == nil {
			t.Fatalf("accepted invalid config %q", contents)
		}
	}

	file := filepath.Join(t.TempDir(), "missing.yaml")
	t.Setenv("APP_CONFIG_FILE", file)
	if _, err := Load(); err == nil || !strings.Contains(err.Error(), "read configuration") {
		t.Fatalf("missing explicit file: %v", err)
	}
}

func TestLoadLokiConfiguration(t *testing.T) {
	t.Chdir(t.TempDir())
	setRequiredEnv(t)
	t.Setenv("APP_CONFIG_FILE", "")
	t.Setenv("APP_HTTP_ADDR", "")
	t.Setenv("HTTP_ADDR", "")
	t.Setenv("APP_LOG_LOKI_USERNAME", "")
	t.Setenv("APP_LOG_LOKI_PASSWORD", "")

	cfg, err := Load()
	if err != nil || cfg.Log.Level != "info" || cfg.Log.Format != "json" || cfg.Log.Service != "golang-hexagonal-base" ||
		cfg.Log.Environment != "local" || cfg.Log.Loki.Enabled || cfg.Log.Loki.BatchSize != 100 {
		t.Fatalf("defaults: %+v, %v", cfg.Log, err)
	}

	yaml := "log:\n  loki:\n    enabled: true\n    url: 'http://loki:3100'\n    flush_interval: 2s\n    labels:\n      env: dev\n"
	if err := os.WriteFile("config.yaml", []byte(yaml), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("APP_LOG_LOKI_USERNAME", "svc")
	t.Setenv("APP_LOG_LOKI_PASSWORD", "pw")
	cfg, err = Load()
	if err != nil {
		t.Fatal(err)
	}
	l := cfg.Log.Loki
	if !l.Enabled || l.URL != "http://loki:3100" || l.FlushInterval.String() != "2s" || l.Labels["env"] != "dev" || l.Username != "svc" || l.Password != "pw" {
		t.Fatalf("loki: %+v", l)
	}

	t.Setenv("APP_LOG_LOKI_PASSWORD", "")
	for _, contents := range []string{
		"log:\n  level: trace\n",
		"log:\n  format: xml\n",
		"log:\n  service: ''\n",
		"log:\n  environment: ' '\n",
		"log:\n  unknown: true\n",
		"log:\n  loki:\n    enabled: true\n    url: 'loki:3100'\n",
		"log:\n  loki:\n    enabled: true\n    url: 'http://u:p@loki:3100'\n",
		"log:\n  loki:\n    enabled: true\n    url: 'http://loki:3100'\n    labels:\n      level: x\n",
		"log:\n  loki:\n    enabled: true\n    url: 'http://loki:3100'\n    batch_size: 0\n",
		"log:\n  loki:\n    enabled: true\n    url: 'http://loki:3100'\n    username: only-user\n",
	} {
		t.Setenv("APP_LOG_LOKI_USERNAME", "")
		if err := os.WriteFile("config.yaml", []byte(contents), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := Load(); err == nil {
			t.Fatalf("accepted invalid config %q", contents)
		}
	}
}

func TestLoadTenantModeConfiguration(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("APP_CONFIG_FILE", "")
	t.Setenv("APP_RUNTIME_MODE", "tenant")
	t.Setenv("APP_DATABASE_DSN", "")
	t.Setenv("APP_JWT_ISSUER", "")
	t.Setenv("APP_JWT_AUDIENCE", "")
	t.Setenv("APP_JWT_SECRET", "")

	// Missing required tenant settings must fail fast.
	if _, err := Load(); err == nil || !strings.Contains(err.Error(), "APP_DATABASE_DSN") {
		t.Fatalf("missing DSN in tenant mode: %v", err)
	}
	t.Setenv("APP_DATABASE_DSN", "postgres://user:pass@127.0.0.1:5432/db?sslmode=disable")
	if _, err := Load(); err == nil || !strings.Contains(err.Error(), "APP_JWT_ISSUER") {
		t.Fatalf("missing JWT issuer in tenant mode: %v", err)
	}
	t.Setenv("APP_JWT_ISSUER", "hexagonal-issuer")
	if _, err := Load(); err == nil || !strings.Contains(err.Error(), "APP_JWT_AUDIENCE") {
		t.Fatalf("missing JWT audience in tenant mode: %v", err)
	}
	t.Setenv("APP_JWT_AUDIENCE", "hexagonal-api")
	t.Setenv("APP_JWT_SECRET", "too-short")
	if _, err := Load(); err == nil || !strings.Contains(err.Error(), "APP_JWT_SECRET") {
		t.Fatalf("short JWT secret in tenant mode: %v", err)
	}

	secret := "0123456789abcdef0123456789abcdef"
	t.Setenv("APP_JWT_SECRET", secret)
	cfg, err := Load()
	if err != nil {
		t.Fatalf("valid tenant config failed: %v", err)
	}
	if cfg.RuntimeMode != RuntimeModeTenant || cfg.JWT.Issuer != "hexagonal-issuer" ||
		cfg.JWT.Audience != "hexagonal-api" || cfg.JWT.Secret != secret {
		t.Fatalf("loaded tenant config = %+v", cfg)
	}

	t.Setenv("APP_RUNTIME_MODE", "unknown")
	if _, err := Load(); err == nil {
		t.Fatal("accepted unknown APP_RUNTIME_MODE")
	}
	t.Setenv("APP_RUNTIME_MODE", "legacy")
	if _, err := Load(); err == nil || !strings.Contains(err.Error(), "legacy was removed") {
		t.Fatalf("legacy runtime mode: %v", err)
	}
}
