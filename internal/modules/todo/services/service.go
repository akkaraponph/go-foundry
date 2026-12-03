package services

import (
	"context"
	"errors"
	"strings"

	"github.com/samber/mo"
	coredomain "golang-hexagonal-base/internal/modules/core/domain"
	coreports "golang-hexagonal-base/internal/modules/core/ports"
	tenant "golang-hexagonal-base/internal/modules/tenant/domain"
	"golang-hexagonal-base/internal/modules/todo/ports"
	apperrors "golang-hexagonal-base/internal/shared/errors"
	"golang-hexagonal-base/internal/shared/pagination"
	"golang-hexagonal-base/internal/shared/serviceopt"
	"golang-hexagonal-base/internal/shared/transaction"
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
	uow  ports.TenantUnitOfWork
	deps serviceopt.Deps
	repo ports.TenantTodoRepository
}

// NewTenantService constructs a tenant-scoped todo service.
func NewTenantService(auth ports.Authorizer, uow ports.TenantUnitOfWork, repo ports.TenantTodoRepository, opts ...serviceopt.Option) ports.TenantTodoService {
	return &TenantService{
		auth: auth,
		uow:  uow,
		repo: repo,
		deps: serviceopt.Apply(opts...),
	}
}

func (s *TenantService) Create(ctx context.Context, actor tenant.UserID, tenantID tenant.TenantID, input ports.TodoInput) mo.Result[coredomain.Todo] {
	if err := ctx.Err(); err != nil {
		return mo.Err[coredomain.Todo](err)
	}
	access, err := s.auth.Require(ctx, actor, tenantID, tenant.PermissionResourcesWrite)
	if err != nil {
		return mo.Err[coredomain.Todo](err)
	}
	record, err := coredomain.NewTodo(s.deps.NewID(), input.Title, input.Description, input.Completed, s.deps.Now())
	if err != nil {
		return mo.Err[coredomain.Todo](mapTodoError(err))
	}
	return mo.TupleToResult(transaction.DoTenant(ctx, s.uow, access, func(txCtx context.Context) (coredomain.Todo, error) {
		if err := s.repo.Create(txCtx, access.TenantID, record); err != nil {
			return coredomain.Todo{}, mapTodoError(err)
		}
		return record, nil
	}))
}

func (s *TenantService) GetByID(ctx context.Context, actor tenant.UserID, tenantID tenant.TenantID, id string) mo.Result[coredomain.Todo] {
	if err := ctx.Err(); err != nil {
		return mo.Err[coredomain.Todo](err)
	}
	access, err := s.auth.Require(ctx, actor, tenantID, tenant.PermissionResourcesRead)
	if err != nil {
		return mo.Err[coredomain.Todo](err)
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return mo.Err[coredomain.Todo](errInvalidID)
	}
	return mo.TupleToResult(transaction.DoTenant(ctx, s.uow, access, func(txCtx context.Context) (coredomain.Todo, error) {
		todo, err := s.repo.GetByID(txCtx, access.TenantID, id)
		return todo, mapTodoError(err)
	}))
}

func (s *TenantService) List(ctx context.Context, actor tenant.UserID, tenantID tenant.TenantID, page, pageSize int) mo.Result[ports.TodoPage] {
	if err := ctx.Err(); err != nil {
		return mo.Err[ports.TodoPage](err)
	}
	access, err := s.auth.Require(ctx, actor, tenantID, tenant.PermissionResourcesRead)
	if err != nil {
		return mo.Err[ports.TodoPage](err)
	}
	page, pageSize = pagination.Normalize(page, pageSize)
	return mo.TupleToResult(transaction.DoTenant(ctx, s.uow, access, func(txCtx context.Context) (ports.TodoPage, error) {
		items, err := s.repo.List(txCtx, access.TenantID, page, pageSize)
		if err != nil {
			return ports.TodoPage{}, mapTodoError(err)
		}
		count, err := s.repo.Count(txCtx, access.TenantID)
		if err != nil {
			return ports.TodoPage{}, mapTodoError(err)
		}
		return ports.TodoPage{Items: items, Count: count}, nil
	}))
}

func (s *TenantService) Update(ctx context.Context, actor tenant.UserID, tenantID tenant.TenantID, id string, input ports.TodoInput) mo.Result[coredomain.Todo] {
	if err := ctx.Err(); err != nil {
		return mo.Err[coredomain.Todo](err)
	}
	access, err := s.auth.Require(ctx, actor, tenantID, tenant.PermissionResourcesWrite)
	if err != nil {
		return mo.Err[coredomain.Todo](err)
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return mo.Err[coredomain.Todo](errInvalidID)
	}
	return mo.TupleToResult(transaction.DoTenant(ctx, s.uow, access, func(txCtx context.Context) (coredomain.Todo, error) {
		existing, err := s.repo.GetByID(txCtx, access.TenantID, id)
		if err != nil {
			return coredomain.Todo{}, mapTodoError(err)
		}
		updated, err := coredomain.NewTodo(existing.ID, input.Title, input.Description, input.Completed, existing.CreatedAt)
		if err != nil {
			return coredomain.Todo{}, mapTodoError(err)
		}
		if err := s.repo.Update(txCtx, access.TenantID, updated); err != nil {
			return coredomain.Todo{}, mapTodoError(err)
		}
		return updated, nil
	}))
}

func (s *TenantService) Delete(ctx context.Context, actor tenant.UserID, tenantID tenant.TenantID, id string) mo.Result[struct{}] {
	if err := ctx.Err(); err != nil {
		return mo.Err[struct{}](err)
	}
	access, err := s.auth.Require(ctx, actor, tenantID, tenant.PermissionResourcesWrite)
	if err != nil {
		return mo.Err[struct{}](err)
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return mo.Err[struct{}](errInvalidID)
	}
	return mo.TupleToResult(transaction.DoTenant(ctx, s.uow, access, func(txCtx context.Context) (struct{}, error) {
		if err := s.repo.Delete(txCtx, access.TenantID, id); err != nil {
			return struct{}{}, mapTodoError(err)
		}
		return struct{}{}, nil
	}))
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
