package repositories

import (
	"context"
	"errors"
	"testing"
	"time"

	journalrepo "golang-hexagonal-base/internal/adapters/repositories/modules/journal"
	todorepo "golang-hexagonal-base/internal/adapters/repositories/modules/todo"
	"golang-hexagonal-base/internal/adapters/repositories/store"
	coredomain "golang-hexagonal-base/internal/core/domain"
	"golang-hexagonal-base/internal/core/ports"
	journaldomain "golang-hexagonal-base/internal/modules/journal/domain"
	journalports "golang-hexagonal-base/internal/modules/journal/ports"
)

func TestFeatureRepositoriesShareTransaction(t *testing.T) {
	shared := store.NewStore()
	todos := todorepo.NewTodoRepository(shared)
	entries := journalrepo.NewJournalRepository(shared)
	todo := coredomain.Todo{ID: "todo-1", Title: "Plan", CreatedAt: time.Now()}
	entry := journaldomain.Entry{ID: "entry-1", Title: "Log", Body: "Body", CreatedAt: time.Now()}
	failed := errors.New("abort")
	err := shared.WithinTx(t.Context(), func(ctx context.Context) error {
		if err := todos.Create(ctx, todo); err != nil {
			return err
		}
		if err := entries.Create(ctx, entry); err != nil {
			return err
		}
		return failed
	})
	if !errors.Is(err, failed) {
		t.Fatalf("transaction error: %v", err)
	}
	if _, err := todos.GetByID(t.Context(), todo.ID); !errors.Is(err, ports.ErrTodoNotFound) {
		t.Fatalf("todo survived rollback: %v", err)
	}
	if _, err := entries.GetByID(t.Context(), entry.ID); !errors.Is(err, journalports.ErrEntryNotFound) {
		t.Fatalf("entry survived rollback: %v", err)
	}
	err = shared.WithinTx(t.Context(), func(ctx context.Context) error {
		if err := todos.Create(ctx, todo); err != nil {
			return err
		}
		return entries.Create(ctx, entry)
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := todos.GetByID(t.Context(), todo.ID); err != nil {
		t.Fatalf("todo missing after commit: %v", err)
	}
	if _, err := entries.GetByID(t.Context(), entry.ID); err != nil {
		t.Fatalf("entry missing after commit: %v", err)
	}
}
