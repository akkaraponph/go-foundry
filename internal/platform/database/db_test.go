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

func TestOpenAndReadinessGuards(t *testing.T) {
	if _, err := database.Open(t.Context(), database.PoolConfig{}); err == nil {
		t.Fatal("Open succeeded with empty DSN")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := database.Open(ctx, database.PoolConfig{DSN: "postgres://localhost/test"}); !errors.Is(err, context.Canceled) {
		t.Fatalf("Open canceled error = %v, want context.Canceled", err)
	}
	if err := database.Ping(t.Context(), nil); err == nil {
		t.Fatal("Ping succeeded with nil DB")
	}
	if err := database.VerifyTenantSchemaReady(t.Context(), nil); err == nil {
		t.Fatal("VerifyTenantSchemaReady succeeded with nil DB")
	}
	if err := database.VerifyTenantSchemaReady(ctx, &gorm.DB{}); !errors.Is(err, context.Canceled) {
		t.Fatalf("VerifyTenantSchemaReady canceled error = %v, want context.Canceled", err)
	}
}
