package ports

import (
	"context"
	"errors"

	"golang-hexagonal-base/internal/modules/core/domain"

	"github.com/samber/mo"
)

var ErrTodoNotFound = errors.New("todo not found")

// TodoRepository is the outbound port for todo storage.
type TodoRepository interface {
	CreateTodo(context.Context, domain.Todo) error
	GetTodoByID(context.Context, string) (domain.Todo, error)
	ListTodos(ctx context.Context, page, pageSize int) ([]domain.Todo, error)
	UpdateTodo(context.Context, domain.Todo) error
	DeleteTodo(context.Context, string) error
}

// TodoInput contains the complete editable fields for a todo.
type TodoInput struct {
	Title       string
	Description string
	Completed   bool
}

// TodoService is the inbound port for todo use cases.
type TodoService interface {
	CreateTodo(context.Context, TodoInput) mo.Result[domain.Todo]
	GetTodoByID(context.Context, string) mo.Result[domain.Todo]
	ListTodos(ctx context.Context, page, pageSize int) mo.Result[[]domain.Todo]
	UpdateTodo(context.Context, string, TodoInput) mo.Result[domain.Todo]
	DeleteTodo(context.Context, string) mo.Result[struct{}]
}
