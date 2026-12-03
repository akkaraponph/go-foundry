package bootstrap

import (
	"bytes"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/gofiber/fiber/v3"
)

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

func TestNewAPIUsesConfiguredLogger(t *testing.T) {
	out := &syncBuffer{}
	app := NewAPI(slog.New(slog.NewJSONHandler(out, nil)))
	app.Get("/boom", func(fiber.Ctx) error { return errors.New("dial db: password=hunter2") })

	send := func(req *http.Request) (*http.Response, string) {
		t.Helper()
		res, err := app.Test(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		body, _ := io.ReadAll(res.Body)
		return res, string(body)
	}

	req := httptest.NewRequest(http.MethodPost, "/users", strings.NewReader(`{"name":"Ada","email":"ada@example.com"}`))
	req.Header.Set("Content-Type", "application/json")
	if res, body := send(req); res.StatusCode != http.StatusOK {
		t.Fatalf("create user = %d %s", res.StatusCode, body)
	}
	if !strings.Contains(out.String(), `"msg":"user created"`) {
		t.Fatalf("event observer did not use configured logger: %s", out.String())
	}

	res, body := send(httptest.NewRequest(http.MethodGet, "/boom", nil))
	if res.StatusCode != http.StatusInternalServerError || strings.Contains(body, "hunter2") {
		t.Fatalf("internal error response = %d %s", res.StatusCode, body)
	}
	if !strings.Contains(out.String(), `"msg":"request failed"`) {
		t.Fatalf("error handler did not use configured logger: %s", out.String())
	}
	if strings.Contains(out.String(), "ada@example.com") {
		t.Fatalf("request body was logged: %s", out.String())
	}
}
