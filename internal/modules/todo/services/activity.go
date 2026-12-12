package services

import (
	"context"
	"strings"
	"time"

	"go-foundry/internal/modules/core/domain"
	core "go-foundry/internal/modules/core/ports"
	"go-foundry/internal/modules/todo/ports"
	apperrors "go-foundry/internal/shared/errors"
	"go-foundry/internal/shared/helpers"
	"go-foundry/internal/shared/pagination"
)

func activity(access core.Access, id, kind string) ports.Activity {
	return ports.Activity{ID: helpers.WithIDGenerator(), TodoID: id, ActorID: string(access.ActorID), Kind: kind, CreatedAt: helpers.WithClock().UTC().Truncate(time.Microsecond)}
}

func (s *TodoService) recordChanges(ctx context.Context, access core.Access, before, after domain.Todo) error {
	w := access.TenantID
	if after.AssigneeID != nil && (before.AssigneeID == nil || *before.AssigneeID != *after.AssigneeID) {
		if e := s.repo.RecordActivity(ctx, w, activity(access, after.ID, "assigned"), *after.AssigneeID); e != nil {
			return e
		}
	}
	if before.Completed == after.Completed {
		return nil
	}
	if !after.Completed {
		return s.repo.RecordActivity(ctx, w, activity(access, after.ID, "reopened"), "")
	}
	event := activity(access, after.ID, "completed")
	if after.Recurrence != nil {
		next, ok := after.Recurrence.Next(*after.DueAt)
		if ok {
			exists, e := s.repo.HasOccurrence(ctx, w, after.ID)
			if e != nil {
				return e
			}
			if !exists {
				child := after
				child.ID = helpers.WithIDGenerator()
				child.Completed = false
				child.CreatedAt = event.CreatedAt
				child.DueAt = &next
				if e = s.repo.CreateTodo(ctx, w, child); e != nil {
					return mapTodoError(e)
				}
				if e = s.repo.CopyLabels(ctx, w, after.ID, child.ID); e != nil {
					return e
				}
				event.NextID = &child.ID
				if child.AssigneeID != nil {
					if e = s.repo.RecordActivity(ctx, w, activity(access, child.ID, "assigned"), *child.AssigneeID); e != nil {
						return e
					}
				}
			}
		}
	}
	return s.repo.RecordActivity(ctx, w, event, "")
}

func (s *TodoService) Comment(ctx context.Context, a core.UserID, w core.TenantID, id, body string) (ports.Activity, error) {
	access, e := s.auth.Require(ctx, a, w, core.PermissionResourcesWrite)
	if e != nil {
		return ports.Activity{}, e
	}
	body = strings.TrimSpace(body)
	if body == "" || len(body) > 2000 || strings.ContainsRune(body, 0) {
		return ports.Activity{}, apperrors.Invalid("todo.comment", "invalid comment")
	}
	var out ports.Activity
	e = s.uow.UnitOfWork(ctx, func(tx context.Context) error {
		tx, err := helpers.BindTenant(tx, s.uow, access)
		if err != nil {
			return err
		}
		todo, err := s.repo.LockTodo(tx, access.TenantID, id)
		if err != nil {
			return mapTodoError(err)
		}
		recipient := ""
		if todo.AssigneeID != nil && *todo.AssigneeID != string(access.ActorID) {
			recipient = *todo.AssigneeID
		}
		event := activity(access, id, "commented")
		event.Body = body
		if err = s.repo.RecordActivity(tx, access.TenantID, event, recipient); err != nil {
			return err
		}
		out = event
		return nil
	})
	if e != nil {
		return ports.Activity{}, e
	}
	return out, nil
}

func (s *TodoService) ListActivity(ctx context.Context, a core.UserID, w core.TenantID, id string, p, size int) (ports.ActivityPage, error) {
	access, e := s.auth.Require(ctx, a, w, core.PermissionResourcesRead)
	if e != nil {
		return ports.ActivityPage{}, e
	}
	p, size = pagination.Normalize(p, size)
	var page ports.ActivityPage
	e = s.uow.UnitOfWork(ctx, func(tx context.Context) error {
		tx, err := helpers.BindTenant(tx, s.uow, access)
		if err != nil {
			return err
		}
		if _, err = s.repo.GetTodoByID(tx, access.TenantID, id); err != nil {
			return mapTodoError(err)
		}
		page, err = s.repo.ListActivity(tx, access.TenantID, id, p, size)
		return err
	})
	if e != nil {
		return ports.ActivityPage{}, e
	}
	return page, nil
}
