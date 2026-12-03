//go:build integration

package integration_test

import (
	"context"
	"errors"
	"math"
	"testing"
	"time"

	userpg "go-foundry/internal/modules/core/adapters/postgres"
	"go-foundry/internal/modules/core/domain"
	"go-foundry/internal/modules/core/ports"
	"go-foundry/internal/platform/database/store"
)

func TestPostgresUserRepository(t *testing.T) {
	env := newIsolatedDB(t, true)
	ctx := t.Context()
	uow := store.NewUnitOfWork(env.RuntimeDB)
	repo := userpg.NewUserRepository(uow)
	first := domain.User{ID: "u1", Name: "One", Email: "one@example.test", CreatedAt: time.Now().UTC().Truncate(time.Microsecond)}
	if err := repo.CreateUser(ctx, first); !errors.Is(err, store.ErrMissingControlTx) {
		t.Fatalf("create outside transaction = %v, want missing transaction", err)
	}
	if _, err := repo.GetUserByID(ctx, first.ID); !errors.Is(err, ports.ErrUserNotFound) {
		t.Fatalf("user after rejected create = %v", err)
	}
	if err := uow.UnitOfWork(ctx, func(txCtx context.Context) error { return repo.CreateUser(txCtx, first) }); err != nil {
		t.Fatal(err)
	}
	duplicate := domain.User{ID: "u2", Name: "Two", Email: "ONE@example.test", CreatedAt: first.CreatedAt}
	if err := uow.UnitOfWork(ctx, func(txCtx context.Context) error { return repo.CreateUser(txCtx, duplicate) }); !errors.Is(err, ports.ErrEmailTaken) {
		t.Fatalf("duplicate email: %v", err)
	}
	got, err := repo.GetUserByID(ctx, first.ID)
	if err != nil || got != first {
		t.Fatalf("get user = %+v, %v", got, err)
	}
	if _, err := repo.GetUserByID(ctx, "missing"); !errors.Is(err, ports.ErrUserNotFound) {
		t.Fatalf("missing user: %v", err)
	}
	users, err := repo.ListUsers(ctx, 1, 10)
	if err != nil || len(users) != 1 || users[0] != first {
		t.Fatalf("list users = %+v, %v", users, err)
	}
	users, err = repo.ListUsers(ctx, math.MaxInt, 100)
	if err != nil || len(users) != 0 {
		t.Fatalf("list beyond end = %+v, %v", users, err)
	}

	rollbackErr := errors.New("rollback")
	err = uow.UnitOfWork(ctx, func(txCtx context.Context) error {
		if err := repo.CreateUser(txCtx, domain.User{ID: "rollback", Name: "Rollback", Email: "rollback@example.test", CreatedAt: first.CreatedAt}); err != nil {
			return err
		}
		return rollbackErr
	})
	if !errors.Is(err, rollbackErr) {
		t.Fatalf("rollback = %v", err)
	}
	if _, err := repo.GetUserByID(ctx, "rollback"); !errors.Is(err, ports.ErrUserNotFound) {
		t.Fatalf("user after rollback = %v", err)
	}
}
