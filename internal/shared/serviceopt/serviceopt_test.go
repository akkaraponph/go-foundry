package serviceopt_test

import (
	"io"
	"log/slog"
	"testing"
	"time"

	"golang-hexagonal-base/internal/shared/serviceopt"
)

func TestApplyDefaults(t *testing.T) {
	d := serviceopt.Apply()
	if d.Now == nil || d.NewID == nil || d.Logger == nil {
		t.Fatalf("Apply() left a nil default: %+v", d)
	}
	if a, b := d.NewID(), d.NewID(); a == "" || a == b {
		t.Fatalf("default NewID returned %q then %q, want distinct non-empty IDs", a, b)
	}
}

func TestApplyOverrides(t *testing.T) {
	fixed := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))

	d := serviceopt.Apply(
		serviceopt.WithClock(func() time.Time { return fixed }),
		serviceopt.WithIDGenerator(func() string { return "id-1" }),
		serviceopt.WithLogger(logger),
	)
	if !d.Now().Equal(fixed) || d.NewID() != "id-1" || d.Logger != logger {
		t.Fatalf("overrides not applied: now=%v id=%q logger=%p", d.Now(), d.NewID(), d.Logger)
	}
}

func TestNilOptionsAndValuesKeepDefaults(t *testing.T) {
	d := serviceopt.Apply(nil, serviceopt.WithClock(nil), serviceopt.WithIDGenerator(nil), serviceopt.WithLogger(nil))
	if d.Now == nil || d.NewID == nil || d.Logger == nil {
		t.Fatalf("nil option cleared a default: %+v", d)
	}
}

func TestLaterOptionWins(t *testing.T) {
	d := serviceopt.Apply(
		serviceopt.WithIDGenerator(func() string { return "first" }),
		serviceopt.WithIDGenerator(func() string { return "second" }),
	)
	if got := d.NewID(); got != "second" {
		t.Fatalf("NewID() = %q, want second", got)
	}
}
