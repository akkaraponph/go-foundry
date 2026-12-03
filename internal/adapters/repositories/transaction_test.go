package repositories

import (
	"context"
	"errors"
	journaldomain "golang-hexagonal-base/internal/modules/journal/domain"
	journalports "golang-hexagonal-base/internal/modules/journal/ports"
	"testing"
	"time"

	todorepo "golang-hexagonal-base/internal/adapters/repositories/modules/todo"
	coredomain "golang-hexagonal-base/internal/modules/core/domain"
	"golang-hexagonal-base/internal/modules/core/ports"
	journalrepo "golang-hexagonal-base/internal/modules/journal/adapters/repositories"
	"golang-hexagonal-base/internal/platform/database/store"
)

func TestFeatureRepositoriesShareTransaction(t *testing.T) {
	shared := store.NewStore()
	todos := todorepo.NewTodoRepository(shared)
	entries := journalrepo.NewJournalRepository(shared)
	todo := coredomain.Todo{ID: "todo-1", Title: "Plan", CreatedAt: time.Now()}
	entry := journaldomain.Entry{ID: "entry-1", Title: "Log", Body: "Body", CreatedAt: time.Now()}
	failed := errors.New("abort")
	err := shared.WithinTx(t.Context(), func(ctx context.Context) error {
		if err := todos.CreateTodo(ctx, todo); err != nil {
			return err
		}
		if err := entries.CreateJournalEntry(ctx, entry); err != nil {
			return err
		}
		return failed
	})
	if !errors.Is(err, failed) {
		t.Fatalf("transaction error: %v", err)
	}
	if _, err := todos.GetTodoByID(t.Context(), todo.ID); !errors.Is(err, ports.ErrTodoNotFound) {
		t.Fatalf("todo survived rollback: %v", err)
	}
	if _, err := entries.GetJournalEntryByID(t.Context(), entry.ID); !errors.Is(err, journalports.ErrEntryNotFound) {
		t.Fatalf("entry survived rollback: %v", err)
	}
	err = shared.WithinTx(t.Context(), func(ctx context.Context) error {
		if err := todos.CreateTodo(ctx, todo); err != nil {
			return err
		}
		return entries.CreateJournalEntry(ctx, entry)
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := todos.GetTodoByID(t.Context(), todo.ID); err != nil {
		t.Fatalf("todo missing after commit: %v", err)
	}
	if _, err := entries.GetJournalEntryByID(t.Context(), entry.ID); err != nil {
		t.Fatalf("entry missing after commit: %v", err)
	}
}
