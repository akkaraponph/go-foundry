package bootstrap_test

import (
	"context"
	"errors"
	"math"
	"testing"

	"golang-hexagonal-base/internal/adapters/bootstrap"
	coredomain "golang-hexagonal-base/internal/core/domain"
	"golang-hexagonal-base/internal/core/ports"
	journaldomain "golang-hexagonal-base/internal/modules/journal/domain"
	journalports "golang-hexagonal-base/internal/modules/journal/ports"
	readingdomain "golang-hexagonal-base/internal/modules/readinglist/domain"
	readinglist "golang-hexagonal-base/internal/modules/readinglist/ports"
)

func TestTodoLifecycle(t *testing.T) {
	ctx := t.Context()
	todos := bootstrap.NewApp().Todo

	if _, err := todos.Create(ctx, ports.TodoInput{Title: " "}).Get(); !errors.Is(err, coredomain.ErrInvalidTodo) {
		t.Fatalf("Create with blank title: %v", err)
	}
	created, err := todos.Create(ctx, ports.TodoInput{Title: " Buy milk "}).Get()
	if err != nil || created.ID == "" || created.Title != "Buy milk" || created.Completed || created.CreatedAt.IsZero() {
		t.Fatalf("Create: (%+v, %v)", created, err)
	}
	updated, err := todos.Update(ctx, " "+created.ID+" ", ports.TodoInput{Title: created.Title, Completed: true}).Get()
	if err != nil || updated.ID != created.ID || updated.CreatedAt != created.CreatedAt || !updated.Completed {
		t.Fatalf("Update: (%+v, %v)", updated, err)
	}
	list, err := todos.List(ctx, 0, 0).Get()
	if err != nil || len(list) != 1 || list[0] != updated {
		t.Fatalf("List: (%+v, %v)", list, err)
	}
	list, err = todos.List(ctx, math.MaxInt, math.MaxInt).Get()
	if err != nil || len(list) != 0 {
		t.Fatalf("List with page out of range: (%+v, %v)", list, err)
	}
	if _, err := todos.Delete(ctx, created.ID).Get(); err != nil {
		t.Fatal(err)
	}
	if _, err := todos.GetByID(ctx, created.ID).Get(); !errors.Is(err, ports.ErrTodoNotFound) {
		t.Fatalf("GetByID after delete: %v", err)
	}
	if _, err := todos.Update(ctx, created.ID, ports.TodoInput{Title: created.Title}).Get(); !errors.Is(err, ports.ErrTodoNotFound) {
		t.Fatalf("Update after delete: %v", err)
	}
}

func TestJournalLifecycle(t *testing.T) {
	ctx := t.Context()
	entries := bootstrap.NewApp().Journal

	if _, err := entries.Create(ctx, journalports.EntryInput{Title: "Monday"}).Get(); !errors.Is(err, journaldomain.ErrInvalidEntry) {
		t.Fatalf("Create without body: %v", err)
	}
	created, err := entries.Create(ctx, journalports.EntryInput{Title: "Monday", Body: " Wrote a draft. "}).Get()
	if err != nil || created.Body != "Wrote a draft." {
		t.Fatalf("Create: (%+v, %v)", created, err)
	}
	updated, err := entries.Update(ctx, created.ID, journalports.EntryInput{Title: "Monday", Body: "Finished the draft."}).Get()
	if err != nil || updated.Body != "Finished the draft." || updated.CreatedAt != created.CreatedAt {
		t.Fatalf("Update: (%+v, %v)", updated, err)
	}
	got, err := entries.GetByID(ctx, created.ID).Get()
	if err != nil || got != updated {
		t.Fatalf("GetByID: (%+v, %v)", got, err)
	}
	if _, err := entries.Delete(ctx, created.ID).Get(); err != nil {
		t.Fatal(err)
	}
	if _, err := entries.Delete(ctx, created.ID).Get(); !errors.Is(err, journalports.ErrEntryNotFound) {
		t.Fatalf("Delete after delete: %v", err)
	}
}

func TestReadingListLifecycle(t *testing.T) {
	ctx := t.Context()
	items := bootstrap.NewApp().ReadingList

	for _, link := range []string{"/article", "ftp://example.com/article", "https://:443/article", "https://secret@example.com", "https://%"} {
		if _, err := items.Create(ctx, readinglist.ItemInput{Title: "Article", URL: link}).Get(); !errors.Is(err, readingdomain.ErrInvalidItem) {
			t.Errorf("Create with URL %q: %v", link, err)
		}
	}

	input := readinglist.ItemInput{Title: "Article", URL: " https://example.com/article "}
	created, err := items.Create(ctx, input).Get()
	if err != nil || created.URL != "https://example.com/article" || created.Read {
		t.Fatalf("Create: (%+v, %v)", created, err)
	}
	input.Read = true
	updated, err := items.Update(ctx, created.ID, input).Get()
	if err != nil || !updated.Read || updated.CreatedAt != created.CreatedAt {
		t.Fatalf("Update: (%+v, %v)", updated, err)
	}

	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := items.Delete(cancelled, created.ID).Get(); !errors.Is(err, context.Canceled) {
		t.Fatalf("Delete with cancelled context: %v", err)
	}
	got, err := items.GetByID(ctx, created.ID).Get()
	if err != nil || got != updated {
		t.Fatalf("GetByID after cancelled delete: (%+v, %v)", got, err)
	}
	if _, err := items.Delete(ctx, created.ID).Get(); err != nil {
		t.Fatal(err)
	}
	if _, err := items.GetByID(ctx, created.ID).Get(); !errors.Is(err, readingdomain.ErrItemNotFound) {
		t.Fatalf("GetByID after delete: %v", err)
	}
}

func TestTransactorRollsBackAcrossFeatures(t *testing.T) {
	ctx := t.Context()
	app := bootstrap.NewApp()
	errAbort := errors.New("abort")

	var todo coredomain.Todo
	var entry journaldomain.Entry
	err := app.Transactor.WithinTx(ctx, func(txCtx context.Context) error {
		var err error
		if todo, err = app.Todo.Create(txCtx, ports.TodoInput{Title: "Plan"}).Get(); err != nil {
			return err
		}
		if entry, err = app.Journal.Create(txCtx, journalports.EntryInput{Title: "Plan", Body: "Started."}).Get(); err != nil {
			return err
		}
		return errAbort
	})
	if !errors.Is(err, errAbort) {
		t.Fatalf("WithinTx = %v, want %v", err, errAbort)
	}
	if _, err := app.Todo.GetByID(ctx, todo.ID).Get(); !errors.Is(err, ports.ErrTodoNotFound) {
		t.Fatalf("todo after rollback: %v", err)
	}
	if _, err := app.Journal.GetByID(ctx, entry.ID).Get(); !errors.Is(err, journalports.ErrEntryNotFound) {
		t.Fatalf("journal entry after rollback: %v", err)
	}

	err = app.Transactor.WithinTx(ctx, func(txCtx context.Context) error {
		var err error
		if todo, err = app.Todo.Create(txCtx, ports.TodoInput{Title: "Ship"}).Get(); err != nil {
			return err
		}
		entry, err = app.Journal.Create(txCtx, journalports.EntryInput{Title: "Ship", Body: "Done."}).Get()
		return err
	})
	if err != nil {
		t.Fatalf("WithinTx commit: %v", err)
	}
	if _, err := app.Todo.GetByID(ctx, todo.ID).Get(); err != nil {
		t.Fatalf("todo after commit: %v", err)
	}
	if _, err := app.Journal.GetByID(ctx, entry.ID).Get(); err != nil {
		t.Fatalf("journal entry after commit: %v", err)
	}
}
