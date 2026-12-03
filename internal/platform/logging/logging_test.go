package logging

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"go.uber.org/zap/zapcore"

	"golang-hexagonal-base/internal/shared/configs"
)

type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}
func (b *lockedBuffer) Sync() error { return nil }
func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

type fakeLoki struct {
	mu       sync.Mutex
	requests []pushRequest
	headers  []http.Header
	status   atomic.Int32
	calls    atomic.Int32
}

func (f *fakeLoki) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.calls.Add(1)
	if r.URL.Path != "/loki/api/v1/push" || r.Method != http.MethodPost {
		http.Error(w, "bad route", http.StatusNotFound)
		return
	}
	if status := int(f.status.Load()); status != 0 {
		http.Error(w, "unavailable", status)
		return
	}
	var req pushRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	f.mu.Lock()
	f.requests = append(f.requests, req)
	f.headers = append(f.headers, r.Header.Clone())
	f.mu.Unlock()
	w.WriteHeader(http.StatusNoContent)
}

func (f *fakeLoki) lines() map[string][]string {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := map[string][]string{}
	for _, req := range f.requests {
		for _, s := range req.Streams {
			for _, v := range s.Values {
				out[s.Stream["level"]] = append(out[s.Stream["level"]], v[1])
			}
		}
	}
	return out
}

func lokiConfig(url string) configs.Log {
	return configs.Log{
		Level:  "info",
		Format: "json",
		Loki: configs.Loki{
			Enabled:       true,
			URL:           url,
			TenantID:      "tenant-a",
			Username:      "user",
			Password:      "secret",
			Labels:        map[string]string{"app": "test"},
			BatchSize:     2,
			FlushInterval: time.Hour, // flush only by size or Close
			Timeout:       time.Second,
			QueueSize:     100,
		},
	}
}

func TestSlogEntriesReachStdoutAndLoki(t *testing.T) {
	fake := &fakeLoki{}
	server := httptest.NewServer(fake)
	defer server.Close()

	stdout := &lockedBuffer{}
	logger, err := New(t.Context(), lokiConfig(server.URL), Options{Stdout: stdout, Stderr: &lockedBuffer{}})
	if err != nil {
		t.Fatal(err)
	}
	log := logger.Slog()
	log.Debug("hidden")
	log.Info("first", "user_id", "u1")
	log.With("component", "test").Error("second")
	log.Info("third")

	if err := logger.Close(t.Context()); err != nil {
		t.Fatalf("close: %v", err)
	}

	if strings.Contains(stdout.String(), "hidden") || !strings.Contains(stdout.String(), `"msg":"first"`) {
		t.Fatalf("stdout = %s", stdout.String())
	}
	lines := fake.lines()
	if len(lines["info"]) != 2 || len(lines["error"]) != 1 || len(lines["debug"]) != 0 {
		t.Fatalf("loki lines = %v", lines)
	}
	if !strings.Contains(lines["info"][0], `"user_id":"u1"`) || !strings.Contains(lines["error"][0], `"component":"test"`) {
		t.Fatalf("missing fields: %v", lines)
	}
	if !strings.Contains(lines["info"][1], `"msg":"third"`) {
		t.Fatalf("pending entry not flushed on close: %v", lines)
	}

	fake.mu.Lock()
	defer fake.mu.Unlock()
	if fake.requests[0].Streams[0].Stream["app"] != "test" {
		t.Fatalf("labels = %v", fake.requests[0].Streams[0].Stream)
	}
	h := fake.headers[0]
	if h.Get("X-Scope-OrgID") != "tenant-a" || h.Get("Content-Type") != "application/json" {
		t.Fatalf("headers = %v", h)
	}
	if user, pass, ok := (&http.Request{Header: h}).BasicAuth(); !ok || user != "user" || pass != "secret" {
		t.Fatal("basic auth missing")
	}
}

func TestLokiRetriesServerErrorsThenSucceeds(t *testing.T) {
	fake := &fakeLoki{}
	fake.status.Store(http.StatusServiceUnavailable)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if fake.calls.Load() == 1 { // second call succeeds
			fake.status.Store(0)
		}
		fake.ServeHTTP(w, r)
	}))
	defer server.Close()

	cfg := lokiConfig(server.URL)
	cfg.Loki.BatchSize = 1
	logger, err := New(t.Context(), cfg, Options{Stdout: &lockedBuffer{}, Stderr: &lockedBuffer{}})
	if err != nil {
		t.Fatal(err)
	}
	logger.Slog().Info("retry me")
	if err := logger.Close(t.Context()); err != nil {
		t.Fatalf("close: %v", err)
	}
	if fake.calls.Load() != 2 || len(fake.lines()["info"]) != 1 {
		t.Fatalf("calls = %d, lines = %v", fake.calls.Load(), fake.lines())
	}
}

func TestLokiClientErrorDropsBatchAndReports(t *testing.T) {
	fake := &fakeLoki{}
	fake.status.Store(http.StatusBadRequest)
	server := httptest.NewServer(fake)
	defer server.Close()

	stderr := &lockedBuffer{}
	cfg := lokiConfig(server.URL)
	cfg.Loki.BatchSize = 1
	logger, err := New(t.Context(), cfg, Options{Stdout: &lockedBuffer{}, Stderr: stderr})
	if err != nil {
		t.Fatal(err)
	}
	logger.Slog().Info("rejected")
	err = logger.Close(t.Context())
	if err == nil || !strings.Contains(err.Error(), "dropped 1") {
		t.Fatalf("close error = %v", err)
	}
	if fake.calls.Load() != 1 {
		t.Fatalf("4xx was retried: %d calls", fake.calls.Load())
	}
	if !strings.Contains(stderr.String(), "loki responded 400") || strings.Contains(stderr.String(), "secret") {
		t.Fatalf("stderr = %q", stderr.String())
	}
}

func TestLokiCloseHonorsDeadlineWhenServerHangs(t *testing.T) {
	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-release:
		case <-r.Context().Done():
		}
	}))
	defer server.Close()
	defer close(release)

	cfg := lokiConfig(server.URL)
	cfg.Loki.Timeout = time.Minute
	logger, err := New(t.Context(), cfg, Options{Stdout: &lockedBuffer{}, Stderr: &lockedBuffer{}})
	if err != nil {
		t.Fatal(err)
	}
	logger.Slog().Info("stuck")

	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	start := time.Now()
	if err := logger.Close(ctx); err == nil {
		t.Fatal("expected deadline error")
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("close took %s", elapsed)
	}
}

func TestLokiFullQueueDropsWithoutBlocking(t *testing.T) {
	sink := &lokiSink{queue: make(chan lokiEntry, 1)}
	sink.enqueue(lokiEntry{line: "a"})
	sink.enqueue(lokiEntry{line: "b"})
	if sink.dropped.Load() != 1 {
		t.Fatalf("dropped = %d", sink.dropped.Load())
	}
}

func TestConcurrentLoggingIsDelivered(t *testing.T) {
	fake := &fakeLoki{}
	server := httptest.NewServer(fake)
	defer server.Close()

	cfg := lokiConfig(server.URL)
	cfg.Loki.BatchSize = 10
	cfg.Loki.QueueSize = 1000
	logger, err := New(t.Context(), cfg, Options{Stdout: zapcore.AddSync(io.Discard), Stderr: &lockedBuffer{}})
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			for range 50 {
				logger.Zap().Info("concurrent")
			}
		})
	}
	wg.Wait()
	if err := logger.Close(t.Context()); err != nil {
		t.Fatalf("close: %v", err)
	}
	if got := len(fake.lines()["info"]); got != 400 {
		t.Fatalf("delivered %d of 400", got)
	}
}

func TestNewWithoutLokiWritesStdoutOnly(t *testing.T) {
	stdout := &lockedBuffer{}
	logger, err := New(t.Context(), configs.Log{Level: "debug", Format: "console"}, Options{Stdout: stdout})
	if err != nil {
		t.Fatal(err)
	}
	logger.Slog().Debug("plain")
	if err := logger.Close(t.Context()); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(stdout.String(), "DEBUG") || !strings.Contains(stdout.String(), "plain") {
		t.Fatalf("stdout = %q", stdout.String())
	}
}

func TestNewAddsServiceFieldsAndHonorsLevel(t *testing.T) {
	stdout := &lockedBuffer{}
	cfg := configs.Log{Level: "warn", Format: "json", Service: "svc-a", Environment: "staging"}
	logger, err := New(t.Context(), cfg, Options{Stdout: stdout, Stderr: &lockedBuffer{}})
	if err != nil {
		t.Fatal(err)
	}
	logger.Slog().Info("dropped")
	logger.Zap().Warn("kept")
	if err := logger.Close(t.Context()); err != nil {
		t.Fatal(err)
	}
	out := stdout.String()
	if strings.Contains(out, "dropped") {
		t.Fatalf("info logged at warn level: %s", out)
	}
	var entry map[string]any
	if err := json.Unmarshal([]byte(strings.TrimSpace(out)), &entry); err != nil {
		t.Fatalf("stdout is not one JSON line: %q", out)
	}
	if entry["msg"] != "kept" || entry["level"] != "warn" || entry["service"] != "svc-a" || entry["environment"] != "staging" {
		t.Fatalf("entry = %v", entry)
	}
}

func TestNewRejectsUnknownLevel(t *testing.T) {
	if _, err := New(t.Context(), configs.Log{Level: "trace", Format: "json"}, Options{}); err == nil {
		t.Fatal("accepted unknown level")
	}
}
