package database_test

import (
	"context"
	"errors"
	"testing"

	"golang-hexagonal-base/internal/platform/database"
	"gorm.io/gorm"
)

func TestAutoMigrateRequiresConnection(t *testing.T) {
	if err := database.AutoMigrate(t.Context(), nil); err == nil {
		t.Fatal("AutoMigrate succeeded without a connection")
	}
}

func TestAutoMigrateCanceledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	// A canceled migration must return before using the connection.
	if err := database.AutoMigrate(ctx, &gorm.DB{}); !errors.Is(err, context.Canceled) {
		t.Fatalf("AutoMigrate error = %v, want context.Canceled", err)
	}
}
