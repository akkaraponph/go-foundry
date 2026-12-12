package services

import (
	"context"
	"errors"
	"strings"
	"time"

	coredomain "go-foundry/internal/modules/core/domain"
	coreports "go-foundry/internal/modules/core/ports"
	"go-foundry/internal/modules/todo/domain"
	"go-foundry/internal/modules/todo/ports"
	"go-foundry/internal/platform/database/store"
	apperrors "go-foundry/internal/shared/errors"
	"go-foundry/internal/shared/helpers"
	"go-foundry/internal/shared/pagination"

	"github.com/samber/mo"
)

var (
	errTodoNotFound          = apperrors.NotFound("todo.not_found", "todo not found")
	errInvalidTodo           = apperrors.Invalid("todo.invalid", "invalid todo title or description")
	errInvalidID             = apperrors.Invalid("todo.invalid_id", "invalid todo id")
	errInvalidAssignee       = apperrors.Invalid("todo.invalid_assignee", "invalid todo assignee")
	errAssigneeNotMember     = apperrors.Invalid("todo.assignee_not_member", "assignee must be an active workspace member")
	errTodoAssignmentChanged = apperrors.Conflict("todo.assignment_changed", "todo project assignment changed concurrently")
	errInvalidFilter         = apperrors.Invalid("todo.invalid_filter", "invalid todo filter")
)

var _ ports.TenantTodoService = (*TodoService)(nil)

// TodoService implements workspace-isolated todo use cases.
type TodoService struct {
	auth ports.Authorizer
	uow  *store.UnitOfWork
	repo ports.TenantTodoRepository
}

// NewTodoService constructs a tenant-scoped todo service.
func NewTodoService(auth ports.Authorizer, uow *store.UnitOfWork, repo ports.TenantTodoRepository) *TodoService {
	return &TodoService{
		auth: auth,
		uow:  uow,
		repo: repo,
	}
}

func (s *TodoService) Create(ctx context.Context, actor coreports.UserID, tenantID coreports.TenantID, input ports.TodoInput) mo.Result[coredomain.Todo] {
	if err := ctx.Err(); err != nil {
		return mo.Err[coredomain.Todo](err)
	}
	access, err := s.auth.Require(ctx, actor, tenantID, coreports.PermissionResourcesWrite)
	if err != nil {
		return mo.Err[coredomain.Todo](err)
	}
	record, err := coredomain.NewTodoWithDetails(
		helpers.WithIDGenerator(),
		input.Title,
		input.Description,
		input.Completed,
		input.AssigneeID,
		input.DueAt,
		helpers.WithClock().Truncate(time.Microsecond),
	)
	if err != nil {
		return mo.Err[coredomain.Todo](mapTodoError(err))
	}
	record.Recurrence = input.Recurrence
	if err = record.Recurrence.Validate(record.DueAt); err != nil {
		return mo.Err[coredomain.Todo](err)
	}
	var out coredomain.Todo
	if err := s.uow.UnitOfWork(ctx, func(txCtx context.Context) error {
		txCtx, err := helpers.BindTenant(txCtx, s.uow, access)
		if err != nil {
			return err
		}
		if record.AssigneeID != nil {
			active, err := s.repo.LockActiveAssignee(txCtx, access.TenantID, coreports.UserID(*record.AssigneeID))
			if err != nil {
				return mapTodoError(err)
			}
			if !active {
				return errAssigneeNotMember
			}
		}
		if _, err := s.assignTodo(txCtx, access.TenantID, &record, coredomain.Todo{}, input); err != nil {
			return err
		}
		if err := s.repo.CreateTodo(txCtx, access.TenantID, record); err != nil {
			return mapTodoError(err)
		}
		if err := s.recordChanges(txCtx, access, coredomain.Todo{}, record); err != nil {
			return err
		}
		out = record
		return nil
	}); err != nil {
		return mo.Err[coredomain.Todo](err)
	}
	return mo.Ok(out)
}

func (s *TodoService) GetByID(ctx context.Context, actor coreports.UserID, tenantID coreports.TenantID, id string) mo.Result[coredomain.Todo] {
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

func (s *TodoService) List(ctx context.Context, actor coreports.UserID, tenantID coreports.TenantID, page, pageSize int) mo.Result[ports.TodoPage] {
	return s.ListFiltered(ctx, actor, tenantID, ports.TodoFilter{}, page, pageSize)
}

func (s *TodoService) ListFiltered(ctx context.Context, actor coreports.UserID, tenantID coreports.TenantID, filter ports.TodoFilter, page, pageSize int) mo.Result[ports.TodoPage] {
	if err := ctx.Err(); err != nil {
		return mo.Err[ports.TodoPage](err)
	}
	access, err := s.auth.Require(ctx, actor, tenantID, coreports.PermissionResourcesRead)
	if err != nil {
		return mo.Err[ports.TodoPage](err)
	}
	normalizedFilter, err := normalizeTodoFilter(filter)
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
		out, err = s.todoPage(txCtx, access.TenantID, normalizedFilter, page, pageSize)
		return err
	}); err != nil {
		return mo.Err[ports.TodoPage](err)
	}
	return mo.Ok(out)
}

func (s *TodoService) Update(ctx context.Context, actor coreports.UserID, tenantID coreports.TenantID, id string, input ports.TodoInput) mo.Result[coredomain.Todo] {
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
		updated, err := coredomain.NewTodoWithDetails(
			existing.ID,
			input.Title,
			input.Description,
			input.Completed,
			input.AssigneeID,
			input.DueAt,
			existing.CreatedAt,
		)
		if err != nil {
			return mapTodoError(err)
		}
		if updated.AssigneeID != nil {
			active, err := s.repo.LockActiveAssignee(txCtx, access.TenantID, coreports.UserID(*updated.AssigneeID))
			if err != nil {
				return mapTodoError(err)
			}
			if !active {
				return errAssigneeNotMember
			}
		}
		previous, err := s.assignTodo(txCtx, access.TenantID, &updated, existing, input)
		if err != nil {
			return err
		}
		// Lock after assignee and parent locks, before checking transitions.
		existing, err = s.repo.LockTodo(txCtx, access.TenantID, id)
		if err != nil {
			return mapTodoError(err)
		}
		updated.Recurrence = existing.Recurrence
		if input.RecurrenceSet || input.Recurrence != nil {
			updated.Recurrence = input.Recurrence
		}
		if err = updated.Recurrence.Validate(updated.DueAt); err != nil {
			return err
		}
		saved, err := s.repo.UpdateTodo(txCtx, access.TenantID, updated, previous)
		if err != nil {
			return mapTodoError(err)
		}
		if err := s.recordChanges(txCtx, access, existing, saved); err != nil {
			return err
		}
		out = saved
		return nil
	}); err != nil {
		return mo.Err[coredomain.Todo](err)
	}
	return mo.Ok(out)
}

func (s *TodoService) Delete(ctx context.Context, actor coreports.UserID, tenantID coreports.TenantID, id string) mo.Result[struct{}] {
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

func normalizeTodoFilter(filter ports.TodoFilter) (ports.TodoFilter, error) {
	if !filter.ValidSearchSort() || !filter.ValidCombination() {
		return ports.TodoFilter{}, errInvalidFilter
	}
	out := ports.TodoFilter{
		Search: strings.TrimSpace(filter.Search), Sort: filter.Sort,
		Unassigned: filter.Unassigned,
		Completed:  filter.Completed,
		HasDueDate: filter.HasDueDate,
	}
	for _, filterID := range []struct {
		input  *string
		target **string
	}{
		{filter.LabelID, &out.LabelID}, {filter.ProjectID, &out.ProjectID}, {filter.MilestoneID, &out.MilestoneID},
	} {
		if filterID.input != nil {
			id, ok := domain.NormalizeResourceID(*filterID.input)
			if !ok {
				return ports.TodoFilter{}, errInvalidFilter
			}
			*filterID.target = &id
		}
	}
	if filter.AssigneeID != nil {
		trimmed := strings.TrimSpace(*filter.AssigneeID)
		if trimmed == "" || strings.ContainsRune(trimmed, 0) {
			return ports.TodoFilter{}, errInvalidFilter
		}
		out.AssigneeID = &trimmed
	}
	if filter.DueBefore != nil {
		utc := filter.DueBefore.UTC()
		out.DueBefore = &utc
	}
	if filter.DueAfter != nil {
		utc := filter.DueAfter.UTC()
		out.DueAfter = &utc
	}
	return out, nil
}

func mapTodoError(err error) error {
	if err == nil {
		return nil
	}
	switch {
	case errors.Is(err, coreports.ErrTodoNotFound):
		return errTodoNotFound.Wrap(err)
	case errors.Is(err, coreports.ErrTodoAssignmentChanged):
		return errTodoAssignmentChanged.Wrap(err)
	case errors.Is(err, coreports.ErrTodoAssigneeNotMember):
		return errAssigneeNotMember.Wrap(err)
	case errors.Is(err, coredomain.ErrInvalidTodo):
		return errInvalidTodo.Wrap(err)
	case errors.Is(err, coredomain.ErrInvalidTodoID):
		return errInvalidID.Wrap(err)
	case errors.Is(err, coredomain.ErrInvalidTodoAssignee):
		return errInvalidAssignee.Wrap(err)
	default:
		return err
	}
}

func (s *TodoService) todoPage(ctx context.Context, w coreports.TenantID, f ports.TodoFilter, p, size int) (ports.TodoPage, error) {
	items, e := s.repo.ListTodos(ctx, w, f, p, size)
	if e != nil {
		return ports.TodoPage{}, mapTodoError(e)
	}
	count, e := s.repo.CountTodos(ctx, w, f)
	if e != nil {
		return ports.TodoPage{}, mapTodoError(e)
	}
	return ports.TodoPage{Items: items, Count: count}, nil
}
