package services

import (
	"context"
	"errors"
	"strings"

	coredomain "go-foundry/internal/modules/core/domain"
	coreports "go-foundry/internal/modules/core/ports"
	"go-foundry/internal/modules/todo/ports"
	"go-foundry/internal/platform/database/store"
	apperrors "go-foundry/internal/shared/errors"
	"go-foundry/internal/shared/helpers"
	"go-foundry/internal/shared/pagination"

	"github.com/samber/mo"
)

var (
	errTodoNotFound = apperrors.NotFound("todo.not_found", "todo not found")
	errInvalidTodo  = apperrors.Invalid("todo.invalid", "invalid todo title or description")
	errInvalidID    = apperrors.Invalid("todo.invalid_id", "invalid todo id")
)

var _ ports.TenantTodoService = (*TenantService)(nil)

// TenantService implements workspace-isolated todo use cases.
type TenantService struct {
	auth ports.Authorizer
	uow  *store.UnitOfWork
	repo ports.TenantTodoRepository
}

// NewTenantService constructs a tenant-scoped todo service.
func NewTenantService(auth ports.Authorizer, uow *store.UnitOfWork, repo ports.TenantTodoRepository) ports.TenantTodoService {
	return &TenantService{
		auth: auth,
		uow:  uow,
		repo: repo,
	}
}

func (s *TenantService) Create(ctx context.Context, actor coreports.UserID, tenantID coreports.TenantID, input ports.TodoInput) mo.Result[coredomain.Todo] {
	if err := ctx.Err(); err != nil {
		return mo.Err[coredomain.Todo](err)
	}
	access, err := s.auth.Require(ctx, actor, tenantID, coreports.PermissionResourcesWrite)
	if err != nil {
		return mo.Err[coredomain.Todo](err)
	}
	record, err := coredomain.NewTodo(helpers.WithIDGenerator(), input.Title, input.Description, input.Completed, helpers.WithClock())
	if err != nil {
		return mo.Err[coredomain.Todo](mapTodoError(err))
	}
	var out coredomain.Todo
	if err := s.uow.UnitOfWork(ctx, func(txCtx context.Context) error {
		txCtx, err := helpers.BindTenant(txCtx, s.uow, access)
		if err != nil {
			return err
		}
		if err := s.repo.CreateTodo(txCtx, access.TenantID, record); err != nil {
			return mapTodoError(err)
		}
		out = record
		return nil
	}); err != nil {
		return mo.Err[coredomain.Todo](err)
	}
	return mo.Ok(out)
}

func (s *TenantService) GetByID(ctx context.Context, actor coreports.UserID, tenantID coreports.TenantID, id string) mo.Result[coredomain.Todo] {
	if err := ctx.Err(); err != nil {
		return mo.Err[coredomain.Todo](err)
	}
	access, err := s.auth.Require(ctx, actor, tenantID, coreports.PermissionResourcesRead)
	if err != nil {
		return mo.Err[coredomain.Todo](err)
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return mo.Err[coredomain.Todo](errInvalidID)
	}
	var out coredomain.Todo
	if err := s.uow.UnitOfWork(ctx, func(txCtx context.Context) error {
		txCtx, err := helpers.BindTenant(txCtx, s.uow, access)
		if err != nil {
			return err
		}
		todo, err := s.repo.GetTodoByID(txCtx, access.TenantID, id)
		if err := mapTodoError(err); err != nil {
			return err
		}
		out = todo
		return nil
	}); err != nil {
		return mo.Err[coredomain.Todo](err)
	}
	return mo.Ok(out)
}

func (s *TenantService) List(ctx context.Context, actor coreports.UserID, tenantID coreports.TenantID, page, pageSize int) mo.Result[ports.TodoPage] {
	if err := ctx.Err(); err != nil {
		return mo.Err[ports.TodoPage](err)
	}
	access, err := s.auth.Require(ctx, actor, tenantID, coreports.PermissionResourcesRead)
	if err != nil {
		return mo.Err[ports.TodoPage](err)
	}
	page, pageSize = pagination.Normalize(page, pageSize)
	var out ports.TodoPage
	if err := s.uow.UnitOfWork(ctx, func(txCtx context.Context) error {
		txCtx, err := helpers.BindTenant(txCtx, s.uow, access)
		if err != nil {
			return err
		}
		items, err := s.repo.ListTodos(txCtx, access.TenantID, page, pageSize)
		if err != nil {
			return mapTodoError(err)
		}
		count, err := s.repo.CountTodos(txCtx, access.TenantID)
		if err != nil {
			return mapTodoError(err)
		}
		out = ports.TodoPage{Items: items, Count: count}
		return nil
	}); err != nil {
		return mo.Err[ports.TodoPage](err)
	}
	return mo.Ok(out)
}

func (s *TenantService) Update(ctx context.Context, actor coreports.UserID, tenantID coreports.TenantID, id string, input ports.TodoInput) mo.Result[coredomain.Todo] {
	if err := ctx.Err(); err != nil {
		return mo.Err[coredomain.Todo](err)
	}
	access, err := s.auth.Require(ctx, actor, tenantID, coreports.PermissionResourcesWrite)
	if err != nil {
		return mo.Err[coredomain.Todo](err)
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return mo.Err[coredomain.Todo](errInvalidID)
	}
	var out coredomain.Todo
	if err := s.uow.UnitOfWork(ctx, func(txCtx context.Context) error {
		txCtx, err := helpers.BindTenant(txCtx, s.uow, access)
		if err != nil {
			return err
		}
		existing, err := s.repo.GetTodoByID(txCtx, access.TenantID, id)
		if err != nil {
			return mapTodoError(err)
		}
		updated, err := coredomain.NewTodo(existing.ID, input.Title, input.Description, input.Completed, existing.CreatedAt)
		if err != nil {
			return mapTodoError(err)
		}
		if err := s.repo.UpdateTodo(txCtx, access.TenantID, updated); err != nil {
			return mapTodoError(err)
		}
		out = updated
		return nil
	}); err != nil {
		return mo.Err[coredomain.Todo](err)
	}
	return mo.Ok(out)
}

func (s *TenantService) Delete(ctx context.Context, actor coreports.UserID, tenantID coreports.TenantID, id string) mo.Result[struct{}] {
	if err := ctx.Err(); err != nil {
		return mo.Err[struct{}](err)
	}
	access, err := s.auth.Require(ctx, actor, tenantID, coreports.PermissionResourcesWrite)
	if err != nil {
		return mo.Err[struct{}](err)
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return mo.Err[struct{}](errInvalidID)
	}
	if err := s.uow.UnitOfWork(ctx, func(txCtx context.Context) error {
		txCtx, err := helpers.BindTenant(txCtx, s.uow, access)
		if err != nil {
			return err
		}
		if err := s.repo.DeleteTodo(txCtx, access.TenantID, id); err != nil {
			return mapTodoError(err)
		}
		return nil
	}); err != nil {
		return mo.Err[struct{}](err)
	}
	return mo.Ok(struct{}{})
}

func mapTodoError(err error) error {
	if err == nil {
		return nil
	}
	switch {
	case errors.Is(err, coreports.ErrTodoNotFound):
		return errTodoNotFound.Wrap(err)
	case errors.Is(err, coredomain.ErrInvalidTodo):
		return errInvalidTodo.Wrap(err)
	case errors.Is(err, coredomain.ErrInvalidTodoID):
		return errInvalidID.Wrap(err)
	default:
		return err
	}
}
