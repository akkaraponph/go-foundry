package services

import (
	"context"
	"strings"
	"time"
	"unicode/utf8"

	core "go-foundry/internal/modules/core/ports"
	"go-foundry/internal/modules/todo/ports"
	apperrors "go-foundry/internal/shared/errors"
	"go-foundry/internal/shared/helpers"
	"go-foundry/internal/shared/pagination"
)

// Recheck active membership inside the transaction and hold its role
// through the operation, including execution of a previously shared view.
func viewTransaction[T any](ctx context.Context, s *TodoService, a core.UserID, w core.TenantID, permission core.Permission, fn func(context.Context, core.Access, bool) (T, error)) (T, error) {
	var zero, out T
	access, e := s.auth.Require(ctx, a, w, permission)
	if e != nil {
		return zero, e
	}
	e = s.uow.UnitOfWork(ctx, func(tx context.Context) error {
		tx, err := helpers.BindTenant(tx, s.uow, access)
		if err != nil {
			return err
		}
		manager, err := s.repo.LockViewMember(tx, access)
		if err != nil {
			return err
		}
		result, err := fn(tx, access, manager)
		if err != nil {
			return err
		}
		out = result
		return nil
	})
	if e != nil {
		return zero, e
	}
	return out, nil
}

func (s *TodoService) editableView(ctx context.Context, a core.Access, id string, manager bool) (ports.View, error) {
	v, e := s.repo.GetView(ctx, a, id, true)
	if e != nil {
		return ports.View{}, e
	}
	if v.CreatorID != string(a.ActorID) && (!v.Shared || !manager) {
		return ports.View{}, ports.ErrViewDenied
	}
	return v, nil
}

func (s *TodoService) SaveView(ctx context.Context, a core.UserID, w core.TenantID, id string, input ports.View) (ports.View, error) {
	return viewTransaction(ctx, s, a, w, core.PermissionResourcesWrite, func(tx context.Context, access core.Access, manager bool) (ports.View, error) {
		v := ports.View{ID: helpers.WithIDGenerator(), CreatorID: string(access.ActorID), CreatedAt: helpers.WithClock().UTC().Truncate(time.Microsecond)}
		var err error
		if id != "" {
			v, err = s.editableView(tx, access, id, manager)
			if err != nil {
				return ports.View{}, err
			}
		}
		v.Name = strings.TrimSpace(input.Name)
		v.Shared = input.Shared
		if v.Name == "" || strings.ContainsRune(v.Name, 0) || utf8.RuneCountInString(v.Name) > 100 {
			return ports.View{}, apperrors.Invalid("view.name", "invalid view name")
		}
		v.Filters, err = normalizeTodoFilter(input.Filters)
		if err != nil {
			return ports.View{}, err
		}
		if err = s.repo.LockReferences(tx, access.TenantID, v.Filters); err != nil {
			return ports.View{}, err
		}
		return v, s.repo.WriteView(tx, access, v, id == "")
	})
}

func (s *TodoService) GetView(ctx context.Context, a core.UserID, w core.TenantID, id string) (ports.View, error) {
	return viewTransaction(ctx, s, a, w, core.PermissionResourcesRead, func(tx context.Context, access core.Access, _ bool) (ports.View, error) {
		return s.repo.GetView(tx, access, id, false)
	})
}

func (s *TodoService) DeleteView(ctx context.Context, a core.UserID, w core.TenantID, id string) error {
	_, e := viewTransaction(ctx, s, a, w, core.PermissionResourcesWrite, func(tx context.Context, access core.Access, manager bool) (struct{}, error) {
		if _, e := s.editableView(tx, access, id, manager); e != nil {
			return struct{}{}, e
		}
		return struct{}{}, s.repo.DeleteView(tx, access, id)
	})
	return e
}

func (s *TodoService) ListViews(ctx context.Context, a core.UserID, w core.TenantID, p, size int) (ports.ViewPage, error) {
	p, size = pagination.Normalize(p, size)
	return viewTransaction(ctx, s, a, w, core.PermissionResourcesRead, func(tx context.Context, access core.Access, _ bool) (ports.ViewPage, error) {
		return s.repo.ListViews(tx, access, p, size)
	})
}

func (s *TodoService) ExecuteView(ctx context.Context, a core.UserID, w core.TenantID, id string, p, size int) (ports.TodoPage, error) {
	p, size = pagination.Normalize(p, size)
	return viewTransaction(ctx, s, a, w, core.PermissionResourcesRead, func(tx context.Context, access core.Access, _ bool) (ports.TodoPage, error) {
		v, e := s.repo.GetView(tx, access, id, false)
		if e != nil {
			return ports.TodoPage{}, e
		}
		f, e := normalizeTodoFilter(v.Filters)
		if e != nil {
			return ports.TodoPage{}, e
		}
		if e = s.repo.LockReferences(tx, access.TenantID, f); e != nil {
			return ports.TodoPage{}, e
		}
		return s.todoPage(tx, access.TenantID, f, p, size)
	})
}
