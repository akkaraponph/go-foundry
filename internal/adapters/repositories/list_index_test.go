package repositories

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	todorepo "golang-hexagonal-base/internal/adapters/repositories/modules/todo"
	"golang-hexagonal-base/internal/adapters/repositories/store"
	coredomain "golang-hexagonal-base/internal/core/domain"
)

func TestTodoListIndexFollowsRollbackAndDelete(t *testing.T) {
	shared := store.NewStore()
	todos := todorepo.NewTodoRepository(shared)
	ctx := t.Context()
	for _, id := range []string{"b", "a"} {
		if err := todos.Create(ctx, coredomain.Todo{ID: id, Title: id, CreatedAt: time.Now()}); err != nil {
			t.Fatal(err)
		}
	}

	failed := errors.New("abort")
	err := shared.WithinTx(ctx, func(txCtx context.Context) error {
		if err := todos.Create(txCtx, coredomain.Todo{ID: "c", Title: "c", CreatedAt: time.Now()}); err != nil {
			return err
		}
		if err := todos.Delete(txCtx, "a"); err != nil {
			return err
		}
		return failed
	})
	if !errors.Is(err, failed) {
		t.Fatal(err)
	}
	assertIDs := func(want ...string) {
		t.Helper()
		got, err := todos.List(ctx, 1, 10)
		if err != nil {
			t.Fatal(err)
		}
		ids := make([]string, len(got))
		for i, todo := range got {
			ids[i] = todo.ID
		}
		if fmt.Sprint(ids) != fmt.Sprint(want) {
			t.Fatalf("ids = %v, want %v", ids, want)
		}
	}
	assertIDs("a", "b") // rollback restored the deleted key and dropped the new one

	if err := todos.Delete(ctx, "a"); err != nil {
		t.Fatal(err)
	}
	assertIDs("b")
}

func TestUserListConcurrentWithCreate(t *testing.T) {
	users := NewUserRepository()
	var wg sync.WaitGroup
	for i := range 4 {
		wg.Go(func() {
			for j := range 50 {
				id := fmt.Sprintf("u%d-%02d", i, j)
				user := coredomain.User{ID: id, Email: id + "@example.com"}
				if err := users.Create(t.Context(), user); err != nil {
					t.Error(err)
				}
			}
		})
		wg.Go(func() {
			for range 50 {
				page, err := users.List(t.Context(), 1, 20)
				if err != nil {
					t.Error(err)
				}
				for k := 1; k < len(page); k++ {
					if page[k-1].ID >= page[k].ID {
						t.Errorf("page out of order: %q >= %q", page[k-1].ID, page[k].ID)
					}
				}
			}
		})
	}
	wg.Wait()
	all, err := users.List(t.Context(), 1, 1000)
	if err != nil || len(all) != 200 {
		t.Fatalf("len = %d, err = %v", len(all), err)
	}
}
