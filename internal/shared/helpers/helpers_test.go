package helpers_test

import (
	"log/slog"
	"testing"
	"time"

	"go-foundry/internal/shared/helpers"
)

func TestServiceDefaults(t *testing.T) {
	before := time.Now()
	now := helpers.WithClock()
	after := time.Now()
	if now.Before(before) || now.After(after) {
		t.Fatalf("WithClock() = %v, outside %v..%v", now, before, after)
	}
	if first, second := helpers.WithIDGenerator(), helpers.WithIDGenerator(); first == "" || first == second {
		t.Fatalf("WithIDGenerator() returned %q then %q, want distinct non-empty IDs", first, second)
	}
	if got := helpers.WithLogger(); got != slog.Default() {
		t.Fatalf("WithLogger() = %p, want slog.Default() %p", got, slog.Default())
	}
}
