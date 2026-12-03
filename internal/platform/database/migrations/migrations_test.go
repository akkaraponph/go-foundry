package migrations

import (
	"context"
	"errors"
	"strings"
	"testing"

	"gorm.io/gorm"
)

func TestRunRequiresConnection(t *testing.T) {
	results, err := Run(t.Context(), nil)
	if err == nil || !strings.Contains(err.Error(), "auto-migrate") {
		t.Fatalf("Run(nil) error = %v, want the AutoMigrate step to fail first", err)
	}
	if results != nil {
		t.Fatalf("Run(nil) results = %v, want goose not to run", results)
	}
}

func TestRunCanceledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	// A canceled run must return before using the connection.
	if _, err := Run(ctx, &gorm.DB{}); !errors.Is(err, context.Canceled) {
		t.Fatalf("Run error = %v, want context.Canceled", err)
	}
}
