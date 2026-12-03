package repositories

import (
	"context"
	"errors"
	"sync"
	"testing"

	"golang-hexagonal-base/internal/core/domain"
	"golang-hexagonal-base/internal/core/ports"
)

func TestUserRepositoryConcurrentEmailConflict(t *testing.T) {
	ctx := t.Context()
	repo := NewUserRepository()
	users := []domain.User{
		{ID: "first", Email: "ada@example.com"},
		{ID: "second", Email: "ADA@example.com"},
	}

	var group sync.WaitGroup
	results := make(chan error, len(users))
	start := make(chan struct{})
	for _, user := range users {
		group.Go(func() {
			<-start
			results <- repo.Create(ctx, user)
		})
	}
	close(start)
	group.Wait()
	close(results)

	var created, conflicts int
	for err := range results {
		switch {
		case err == nil:
			created++
		case errors.Is(err, ports.ErrEmailTaken):
			conflicts++
		default:
			t.Errorf("unexpected Create error: %v", err)
		}
	}
	if created != 1 || conflicts != 1 {
		t.Fatalf("Create returned %d successes and %d conflicts, want one of each", created, conflicts)
	}
	got, err := repo.List(ctx, 1, 20)
	if err != nil || len(got) != 1 {
		t.Fatalf("List = (%v, %v), want exactly one stored user", got, err)
	}
}

func TestUserRepositoryFailedCreateLeavesEmailAvailable(t *testing.T) {
	ctx := t.Context()
	repo := NewUserRepository()
	if err := repo.Create(ctx, domain.User{ID: "first", Email: "first@example.com"}); err != nil {
		t.Fatal(err)
	}
	user := domain.User{ID: "first", Email: "second@example.com"}
	if err := repo.Create(ctx, user); !errors.Is(err, ports.ErrEmailTaken) {
		t.Fatalf("Create with duplicate ID = %v, want conflict", err)
	}

	user.ID = "second"
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if err := repo.Create(cancelled, user); !errors.Is(err, context.Canceled) {
		t.Fatalf("Create with cancelled context = %v, want context.Canceled", err)
	}
	if err := repo.Create(ctx, user); err != nil {
		t.Fatalf("Create after failed attempts = %v", err)
	}
}
