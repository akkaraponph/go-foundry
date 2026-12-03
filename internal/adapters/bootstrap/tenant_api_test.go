package bootstrap

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"go-foundry/internal/shared/configs"
	apperrors "go-foundry/internal/shared/errors"

	"github.com/gofiber/fiber/v3"
	"github.com/jackc/pgx/v5/pgconn"
)

// These tests cover the HTTP shell that needs no database: security headers,
// rate limits, the error handler, and startup validation that runs before
// PostgreSQL is contacted. Database-backed behavior is covered by the
// integration suite.

type staticVerifier struct{}

func (staticVerifier) Verify(string) (string, error) { return "", errors.New("not used") }

type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func newTestApp(logger *slog.Logger) *fiber.App {
	return newTenantFiberApp(&runtime{}, staticVerifier{}, logger)
}

func get(t *testing.T, app *fiber.App, path string) (*http.Response, string) {
	t.Helper()
	res, err := app.Test(httptest.NewRequest(http.MethodGet, path, nil))
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	body, _ := io.ReadAll(res.Body)
	return res, string(body)
}

func TestSecurityHeaders(t *testing.T) {
	res, _ := get(t, newTestApp(nil), "/health")
	if res.StatusCode != http.StatusOK {
		t.Fatalf("GET /health = %d", res.StatusCode)
	}
	for header, want := range map[string]string{
		"Content-Security-Policy": "default-src 'none'; frame-ancestors 'none'",
		"X-Frame-Options":         "DENY",
		"Referrer-Policy":         "no-referrer",
		"X-Content-Type-Options":  "nosniff",
	} {
		if got := res.Header.Get(header); got != want {
			t.Errorf("%s = %q, want %q", header, got, want)
		}
	}
	if res.Header.Get("X-Request-ID") == "" {
		t.Error("response lacks a correlation id")
	}
}

func TestHealthEndpointsAreNotRateLimitedAndLegacyRoutesAreAbsent(t *testing.T) {
	app := newTestApp(nil)
	if res, _ := get(t, app, "/readyz"); res.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("GET /readyz = %d, want 503 without database", res.StatusCode)
	}
	for range requestsPerMinute + 20 {
		if res, _ := get(t, app, "/health"); res.StatusCode != http.StatusOK {
			t.Fatalf("GET /health = %d, want it never throttled", res.StatusCode)
		}
	}
	for _, path := range []string{"/healthz", "/users", "/journal-entries", "/reading-list-items", "/todos"} {
		if res, _ := get(t, app, path); res.StatusCode != http.StatusNotFound {
			t.Errorf("GET %s = %d, want 404 (unscoped routes were removed)", path, res.StatusCode)
		}
	}
}

func TestDatabaseFailureCategory(t *testing.T) {
	tests := []struct {
		name string
		err  error
		want string
	}{
		{name: "canceled", err: context.Canceled, want: "canceled"},
		{name: "timeout", err: context.DeadlineExceeded, want: "timeout"},
		{name: "unavailable", err: &pgconn.PgError{Code: "57P01"}, want: "unavailable"},
		{name: "retryable transaction", err: apperrors.ErrRepositoryRetryTransaction, want: "transaction_retryable"},
		{name: "other database error", err: errors.New("database failure"), want: "database_error"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := databaseFailureCategory(t.Context(), tt.err); got != tt.want {
				t.Fatalf("databaseFailureCategory() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestGlobalRequestLimitAndWorkspaceAuthentication(t *testing.T) {
	app := newTestApp(nil)
	for i := range requestsPerMinute {
		if res, _ := get(t, app, "/workspaces/ws/todos"); res.StatusCode != http.StatusUnauthorized {
			t.Fatalf("request %d = %d, want 401 without a bearer token", i+1, res.StatusCode)
		}
	}
	if res, _ := get(t, app, "/workspaces/ws/todos"); res.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("request over the limit = %d, want 429", res.StatusCode)
	}
}

func TestErrorHandlerUsesConfiguredLoggerWithoutLeakingDetails(t *testing.T) {
	out := &syncBuffer{}
	app := newTestApp(slog.New(slog.NewJSONHandler(out, nil)))
	app.Get("/boom", func(fiber.Ctx) error { return errors.New("dial db: password=hunter2") })

	res, body := get(t, app, "/boom")
	if res.StatusCode != http.StatusInternalServerError || strings.Contains(body, "hunter2") {
		t.Fatalf("internal error response = %d %s", res.StatusCode, body)
	}
	if !strings.Contains(out.String(), `"msg":"request failed"`) || !strings.Contains(out.String(), "correlation_id") {
		t.Fatalf("error handler did not log through the configured logger: %s", out.String())
	}
}

func TestStartupValidationFailsBeforeContactingTheDatabase(t *testing.T) {
	cfg := configs.Config{
		RuntimeMode: configs.RuntimeModeTenant,
		Database:    configs.Database{DSN: "postgres://nobody@127.0.0.1:1/none?sslmode=disable&connect_timeout=1"},
		JWT:         configs.JWT{Issuer: "i", Audience: "a", Secret: "short"},
	}
	if _, err := NewTenantAPI(t.Context(), cfg, nil); err == nil || !strings.Contains(err.Error(), "JWT") {
		t.Fatalf("short JWT secret = %v, want a JWT setup error", err)
	}
	for _, mode := range []string{"legacy", "unknown"} {
		cfg.RuntimeMode = mode
		if _, err := BuildAPI(t.Context(), cfg, nil); err == nil || !strings.Contains(err.Error(), "unsupported runtime_mode") {
			t.Errorf("BuildAPI(%q) = %v, want unsupported runtime_mode", mode, err)
		}
	}
	canceled, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := NewTenantAPI(canceled, cfg, nil); !errors.Is(err, context.Canceled) {
		t.Errorf("canceled context = %v", err)
	}
}
