package bootstrap

import (
	"errors"

	todopg "go-foundry/internal/modules/todo/adapters/repositories"
	"go-foundry/internal/platform/database/store"

	"github.com/samber/do/v2"
)

func newTodoRepository(uow *store.UnitOfWork) (*todopg.TodoRepository, error) {
	if uow == nil {
		return nil, errors.New("todo repository unit of work is nil")
	}

	injector := do.New()
	do.ProvideValue(injector, uow)
	do.Provide[*todopg.TodoRepository](injector, func(i do.Injector) (*todopg.TodoRepository, error) {
		return todopg.NewTodoRepository(do.MustInvoke[*store.UnitOfWork](i)), nil
	})
	return do.Invoke[*todopg.TodoRepository](injector)
}
