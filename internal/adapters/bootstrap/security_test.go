package bootstrap

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSecurityHeaders(t *testing.T) {
	app := NewAPI(nil)
	res, err := app.Test(httptest.NewRequest(http.MethodGet, "/users", nil))
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	for header, want := range map[string]string{
		"Content-Security-Policy": "default-src 'none'; frame-ancestors 'none'",
		"X-Frame-Options":         "DENY",
		"X-Content-Type-Options":  "nosniff",
		"Referrer-Policy":         "no-referrer",
	} {
		if got := res.Header.Get(header); got != want {
			t.Errorf("%s = %q, want %q", header, got, want)
		}
	}
}

func TestRegistrationIsRateLimited(t *testing.T) {
	app := NewAPI(nil)
	post := func(i int) *http.Response {
		t.Helper()
		body := fmt.Sprintf(`{"name":"User %d","email":"u%d@example.com"}`, i, i)
		req := httptest.NewRequest(http.MethodPost, "/users", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		res, err := app.Test(req)
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	for i := range registrationsPerMinute {
		res := post(i)
		res.Body.Close()
		if res.StatusCode != http.StatusOK {
			t.Fatalf("registration %d: status %d", i, res.StatusCode)
		}
	}
	res := post(registrationsPerMinute)
	defer res.Body.Close()
	body, _ := io.ReadAll(res.Body)
	if res.StatusCode != http.StatusTooManyRequests || !strings.Contains(string(body), `"message":"too many requests"`) {
		t.Fatalf("over limit: %d %s", res.StatusCode, body)
	}
	if res.Header.Get("Retry-After") == "" {
		t.Error("missing Retry-After header")
	}

	// Reads and health probes keep working once registration is throttled.
	for _, path := range []string{"/users", "/healthz"} {
		res, err := app.Test(httptest.NewRequest(http.MethodGet, path, nil))
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != http.StatusOK {
			t.Fatalf("GET %s: status %d", path, res.StatusCode)
		}
	}
}

func TestHealthzIsNotRateLimited(t *testing.T) {
	app := NewAPI(nil)
	for i := range requestsPerMinute + 5 {
		res, err := app.Test(httptest.NewRequest(http.MethodGet, "/healthz", nil))
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != http.StatusOK {
			t.Fatalf("probe %d: status %d", i, res.StatusCode)
		}
	}
}

func TestGlobalRequestLimit(t *testing.T) {
	app := NewAPI(nil)
	var last int
	for range requestsPerMinute + 1 {
		res, err := app.Test(httptest.NewRequest(http.MethodGet, "/users", nil))
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		last = res.StatusCode
	}
	if last != http.StatusTooManyRequests {
		t.Fatalf("request %d: status %d", requestsPerMinute+1, last)
	}
}
