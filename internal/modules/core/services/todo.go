package services

import (
	"context"
	"crypto/rand"
	"strings"
	"time"

	"golang-hexagonal-base/internal/modules/core/domain"
	"golang-hexagonal-base/internal/modules/core/ports"
	"golang-hexagonal-base/internal/shared/pagination"

	"github.com/samber/mo"
)

// TodoService implements the todo use cases.
type TodoService struct {
	repo ports.TodoRepository
}

func NewTodoService(repo ports.TodoRepository) ports.TodoService {
	return &TodoService{repo: repo}
}

func (s *TodoService) CreateTodo(ctx context.Context, input ports.TodoInput) mo.Result[domain.Todo] {
	if err := ctx.Err(); err != nil {
		return mo.Err[domain.Todo](err)
	}
	record, err := domain.NewTodo(rand.Text(), input.Title, input.Description, input.Completed, time.Now())
	if err != nil {
		return mo.Err[domain.Todo](err)
	}
	return mo.TupleToResult(record, s.repo.CreateTodo(ctx, record))
}

func (s *TodoService) GetTodoByID(ctx context.Context, id string) mo.Result[domain.Todo] {
	id = strings.TrimSpace(id)
	if id == "" {
		return mo.Err[domain.Todo](domain.ErrInvalidTodoID)
	}
	return mo.TupleToResult(s.repo.GetTodoByID(ctx, id))
}

func (s *TodoService) ListTodos(ctx context.Context, page, pageSize int) mo.Result[[]domain.Todo] {
	page, pageSize = pagination.Normalize(page, pageSize)
	return mo.TupleToResult(s.repo.ListTodos(ctx, page, pageSize))
}

func (s *TodoService) UpdateTodo(ctx context.Context, id string, input ports.TodoInput) mo.Result[domain.Todo] {
	existing, err := s.GetTodoByID(ctx, id).Get()
	if err != nil {
		return mo.Err[domain.Todo](err)
	}
	record, err := domain.NewTodo(existing.ID, input.Title, input.Description, input.Completed, existing.CreatedAt)
	if err != nil {
		return mo.Err[domain.Todo](err)
	}
	return mo.TupleToResult(record, s.repo.UpdateTodo(ctx, record))
}

func (s *TodoService) DeleteTodo(ctx context.Context, id string) mo.Result[struct{}] {
	id = strings.TrimSpace(id)
	if id == "" {
		return mo.Err[struct{}](domain.ErrInvalidTodoID)
	}
	return mo.TupleToResult(struct{}{}, s.repo.DeleteTodo(ctx, id))
}
