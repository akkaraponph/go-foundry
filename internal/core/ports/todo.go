package ports

import (
	"context"
	"errors"

	"golang-hexagonal-base/internal/core/domain"

	"github.com/samber/mo"
)

var ErrTodoNotFound = errors.New("todo not found")

// TodoRepository is the outbound port for todo storage.
type TodoRepository interface {
	Create(context.Context, domain.Todo) error
	GetByID(context.Context, string) (domain.Todo, error)
	List(ctx context.Context, page, pageSize int) ([]domain.Todo, error)
	Update(context.Context, domain.Todo) error
	Delete(context.Context, string) error
}

// TodoInput contains the complete editable fields for a todo.
type TodoInput struct {
	Title       string
	Description string
	Completed   bool
}

// TodoService is the inbound port for todo use cases.
type TodoService interface {
	Create(context.Context, TodoInput) mo.Result[domain.Todo]
	GetByID(context.Context, string) mo.Result[domain.Todo]
	List(ctx context.Context, page, pageSize int) mo.Result[[]domain.Todo]
	Update(context.Context, string, TodoInput) mo.Result[domain.Todo]
	Delete(context.Context, string) mo.Result[struct{}]
}
