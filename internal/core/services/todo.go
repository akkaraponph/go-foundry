package services

import (
	"context"
	"crypto/rand"
	"strings"
	"time"

	"golang-hexagonal-base/internal/core/domain"
	"golang-hexagonal-base/internal/core/ports"
	"golang-hexagonal-base/internal/shared/pagination"

	"github.com/samber/mo"
)

var _ ports.TodoService = (*TodoService)(nil)

// TodoService implements the todo use cases.
type TodoService struct {
	repo ports.TodoRepository
}

func NewTodoService(repo ports.TodoRepository) ports.TodoService {
	return &TodoService{repo: repo}
}

func (s *TodoService) Create(ctx context.Context, input ports.TodoInput) mo.Result[domain.Todo] {
	if err := ctx.Err(); err != nil {
		return mo.Err[domain.Todo](err)
	}
	record, err := domain.NewTodo(rand.Text(), input.Title, input.Description, input.Completed, time.Now())
	if err != nil {
		return mo.Err[domain.Todo](err)
	}
	return mo.TupleToResult(record, s.repo.Create(ctx, record))
}

func (s *TodoService) GetByID(ctx context.Context, id string) mo.Result[domain.Todo] {
	id = strings.TrimSpace(id)
	if id == "" {
		return mo.Err[domain.Todo](domain.ErrInvalidTodoID)
	}
	return mo.TupleToResult(s.repo.GetByID(ctx, id))
}

func (s *TodoService) List(ctx context.Context, page, pageSize int) mo.Result[[]domain.Todo] {
	page, pageSize = pagination.Normalize(page, pageSize)
	return mo.TupleToResult(s.repo.List(ctx, page, pageSize))
}

func (s *TodoService) Update(ctx context.Context, id string, input ports.TodoInput) mo.Result[domain.Todo] {
	existing, err := s.GetByID(ctx, id).Get()
	if err != nil {
		return mo.Err[domain.Todo](err)
	}
	record, err := domain.NewTodo(existing.ID, input.Title, input.Description, input.Completed, existing.CreatedAt)
	if err != nil {
		return mo.Err[domain.Todo](err)
	}
	return mo.TupleToResult(record, s.repo.Update(ctx, record))
}

func (s *TodoService) Delete(ctx context.Context, id string) mo.Result[struct{}] {
	id = strings.TrimSpace(id)
	if id == "" {
		return mo.Err[struct{}](domain.ErrInvalidTodoID)
	}
	return mo.TupleToResult(struct{}{}, s.repo.Delete(ctx, id))
}
