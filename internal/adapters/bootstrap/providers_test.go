package bootstrap

import (
	"errors"
	"testing"

	"go-foundry/internal/platform/database/store"

	"github.com/samber/do/v2"
)

func TestNewTodoRepository(t *testing.T) {
	repo, err := newTodoRepository(store.NewUnitOfWork(nil))
	if err != nil {
		t.Fatalf("newTodoRepository() error = %v", err)
	}
	if repo == nil {
		t.Fatal("newTodoRepository() returned nil repository")
	}

	if _, err := newTodoRepository(nil); err == nil {
		t.Fatal("newTodoRepository(nil) error = nil, want an error")
	}
}

func TestProviderFailure(t *testing.T) {
	want := errors.New("provider failed")
	injector := do.New()
	do.Provide[int](injector, func(do.Injector) (int, error) {
		return 0, want
	})
	if _, err := do.Invoke[int](injector); !errors.Is(err, want) {
		t.Fatalf("do.Invoke() error = %v, want wrapped %v", err, want)
	}
}
