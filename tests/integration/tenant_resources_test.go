//go:build integration

package integration_test

import (
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	journalpg "go-foundry/internal/modules/journal/adapters/postgres"
	journalports "go-foundry/internal/modules/journal/ports"
	journalservices "go-foundry/internal/modules/journal/services"
	tenant "go-foundry/internal/modules/tenant/domain"
	todopg "go-foundry/internal/modules/todo/adapters/repositories"
	todoports "go-foundry/internal/modules/todo/ports"
	todoservices "go-foundry/internal/modules/todo/services"
	apperrors "go-foundry/internal/shared/errors"

	"go-foundry/internal/modules/journal/domain"
)

func TestJournalServiceLifecycleAuthorizationAndIsolation(t *testing.T) {
	fx := newTenantResourceFixture(t)
	ctx := t.Context()
	svc := journalservices.NewJournalService(fx.auth, fx.scoped, journalpg.NewJournalEntryRepository(fx.scoped))

	// A rejected create stores nothing.
	_, err := svc.Create(ctx, "u-owner", fx.wsA, journalports.EntryInput{Title: "Monday"}).Get()
	requireKind(t, "create without body", err, apperrors.KindInvalid)

	before := time.Now()
	created, err := svc.Create(ctx, "u-owner", fx.wsA, journalports.EntryInput{Title: " Monday ", Body: " Wrote a draft. "}).Get()
	after := time.Now()
	if err != nil || created.ID == "" || created.Body != "Wrote a draft." {
		t.Fatalf("Create = (%+v, %v)", created, err)
	}
	recentTimestamp(t, created.CreatedAt, before, after)
	updated, err := svc.Update(ctx, "u-owner", fx.wsA, created.ID, journalports.EntryInput{Title: "Monday", Body: "Finished."}).Get()
	if err != nil || updated.Body != "Finished." {
		t.Fatalf("Update = (%+v, %v)", updated, err)
	}
	persistedTimestamp(t, updated.CreatedAt, created.CreatedAt)
	got, err := svc.GetByID(ctx, "u-owner", fx.wsA, created.ID).Get()
	if err != nil || got != updated {
		t.Fatalf("GetByID = (%+v, %v), want %+v", got, err, updated)
	}
	page, err := svc.List(ctx, "u-owner", fx.wsA, 1, 10).Get()
	if err != nil || page.Count != 1 || len(page.Items) != 1 || page.Items[0] != updated {
		t.Fatalf("List = (%+v, %v)", page, err)
	}

	// Denied actors: matching error, zero value, and nothing written.
	for _, d := range deniedActors {
		if got, err := svc.Create(ctx, d.actor, fx.wsA, journalports.EntryInput{Title: "x", Body: "y"}).Get(); !errors.Is(err, d.want) || got != (domain.Entry{}) {
			t.Fatalf("Create as %q = (%+v, %v), want zero and %v", d.actor, got, err, d.want)
		}
		if _, err := svc.Delete(ctx, d.actor, fx.wsA, created.ID).Get(); !errors.Is(err, d.want) {
			t.Fatalf("Delete as %q = %v, want %v", d.actor, err, d.want)
		}
	}

	// Another workspace cannot see, change or delete the row, and its list is empty.
	if _, err := svc.GetByID(ctx, "u-other", fx.wsB, created.ID).Get(); err == nil {
		t.Fatal("cross-tenant GetByID succeeded")
	} else {
		requireKind(t, "cross-tenant GetByID", err, apperrors.KindNotFound)
	}
	_, err = svc.Update(ctx, "u-other", fx.wsB, created.ID, journalports.EntryInput{Title: "x", Body: "y"}).Get()
	requireKind(t, "cross-tenant Update", err, apperrors.KindNotFound)
	_, err = svc.Delete(ctx, "u-other", fx.wsB, created.ID).Get()
	requireKind(t, "cross-tenant Delete", err, apperrors.KindNotFound)
	// The owner of wsA must not reach wsB at all.
	if _, err := svc.List(ctx, "u-owner", fx.wsB, 1, 10).Get(); !errors.Is(err, tenant.ErrWorkspaceNotFound) {
		t.Fatalf("cross-workspace List = %v, want ErrWorkspaceNotFound", err)
	}
	if pageB, err := svc.List(ctx, "u-other", fx.wsB, 1, 10).Get(); err != nil || pageB.Count != 0 {
		t.Fatalf("wsB List = (%+v, %v), want empty", pageB, err)
	}

	if _, err := svc.Delete(ctx, "u-owner", fx.wsA, created.ID).Get(); err != nil {
		t.Fatal(err)
	}
	_, err = svc.Delete(ctx, "u-owner", fx.wsA, created.ID).Get()
	requireKind(t, "second Delete", err, apperrors.KindNotFound)
}

// Concurrent updates of one row from separate sessions: each commits whole, the
// row ends as exactly one of the submitted values, and none is torn or lost
// into a mix. Updates racing a delete never resurrect the row.
func TestConcurrentUpdatesSerializeOnTheRow(t *testing.T) {
	fx := newTenantResourceFixture(t)
	ctx := t.Context()
	todos := todoservices.NewTodoService(fx.auth, fx.scoped, todopg.NewTodoRepository(fx.scoped))
	journal := journalservices.NewJournalService(fx.auth, fx.scoped, journalpg.NewJournalEntryRepository(fx.scoped))

	todo, err := todos.Create(ctx, "u-owner", fx.wsA, todoports.TodoInput{Title: "start"}).Get()
	if err != nil {
		t.Fatal(err)
	}
	entry, err := journal.Create(ctx, "u-owner", fx.wsA, journalports.EntryInput{Title: "start", Body: "start"}).Get()
	if err != nil {
		t.Fatal(err)
	}

	const writers = 10
	var wg sync.WaitGroup
	errs := make(chan error, 2*writers)
	for i := range writers {
		wg.Go(func() {
			title := fmt.Sprintf("title-%d", i)
			_, err := todos.Update(ctx, "u-owner", fx.wsA, todo.ID, todoports.TodoInput{Title: title, Description: title, Completed: i%2 == 0}).Get()
			errs <- err
		})
		wg.Go(func() {
			text := fmt.Sprintf("text-%d", i)
			_, err := journal.Update(ctx, "u-owner", fx.wsA, entry.ID, journalports.EntryInput{Title: text, Body: text}).Get()
			errs <- err
		})
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent update: %v", err)
		}
	}
	gotTodo, err := todos.GetByID(ctx, "u-owner", fx.wsA, todo.ID).Get()
	if err != nil {
		t.Fatal(err)
	}
	var idx int
	if _, err := fmt.Sscanf(gotTodo.Title, "title-%d", &idx); err != nil || gotTodo.Description != gotTodo.Title || gotTodo.Completed != (idx%2 == 0) {
		t.Fatalf("todo ended torn or unexpected: %+v", gotTodo)
	}
	gotEntry, err := journal.GetByID(ctx, "u-owner", fx.wsA, entry.ID).Get()
	if err != nil || gotEntry.Title != gotEntry.Body || len(gotEntry.Title) < 6 {
		t.Fatalf("entry ended torn or unexpected: (%+v, %v)", gotEntry, err)
	}
	if !gotTodo.CreatedAt.Equal(todo.CreatedAt) || !gotEntry.CreatedAt.Equal(entry.CreatedAt) {
		t.Fatal("created_at changed by update")
	}

	// Updates racing a delete: each either commits before it or reports not found.
	var wg2 sync.WaitGroup
	results := make(chan error, writers+1)
	for i := range writers {
		wg2.Go(func() {
			_, err := todos.Update(ctx, "u-owner", fx.wsA, todo.ID, todoports.TodoInput{Title: fmt.Sprintf("late-%d", i)}).Get()
			results <- err
		})
	}
	wg2.Go(func() {
		_, err := todos.Delete(ctx, "u-owner", fx.wsA, todo.ID).Get()
		results <- err
	})
	wg2.Wait()
	close(results)
	for err := range results {
		if err == nil {
			continue
		}
		if kind, ok := errorKind(err); !ok || kind != apperrors.KindNotFound {
			t.Fatalf("update/delete race returned %v, want success or not found", err)
		}
	}
	if _, err := todos.GetByID(ctx, "u-owner", fx.wsA, todo.ID).Get(); err == nil {
		t.Fatal("deleted todo reappeared after racing updates")
	}
}
