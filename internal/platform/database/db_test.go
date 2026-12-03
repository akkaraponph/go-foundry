package database_test

import (
	"context"
	"errors"
	"net"
	"testing"
	"time"

	"go-foundry/internal/platform/database"

	"gorm.io/gorm"
)

func TestOpenHonorsDeadlineWhenServerDoesNotRespond(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	done := make(chan struct{})
	go func() {
		defer close(done)
		conn, err := listener.Accept()
		if err == nil {
			defer conn.Close()
			var b [1]byte
			for {
				if _, err := conn.Read(b[:]); err != nil {
					return
				}
			}
		}
	}()
	ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()
	_, err = database.Open(ctx, database.PoolConfig{DSN: "postgres://user:pass@" + listener.Addr().String() + "/test?sslmode=disable"})
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("Open error = %v, want context deadline exceeded", err)
	}
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("connection did not close after deadline")
	}
}

func TestOpenUsesDefaultFiveSecondPingDeadline(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	done := make(chan struct{})
	go func() {
		defer close(done)
		conn, err := listener.Accept()
		if err == nil {
			defer conn.Close()
			var b [1]byte
			for {
				if _, err := conn.Read(b[:]); err != nil {
					return
				}
			}
		}
	}()

	ctx, cancel := context.WithTimeout(t.Context(), 7*time.Second)
	defer cancel()
	start := time.Now()
	_, err = database.Open(ctx, database.PoolConfig{DSN: "postgres://user:pass@" + listener.Addr().String() + "/test?sslmode=disable"})
	elapsed := time.Since(start)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("Open error = %v, want its default ping deadline", err)
	}
	if elapsed < 4*time.Second || elapsed > 6500*time.Millisecond {
		t.Fatalf("Open returned after %s, want the default five-second bound", elapsed)
	}
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("connection did not close after the default ping deadline")
	}
}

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
