package ports

import (
	"context"
	"strings"
	"time"

	core "go-foundry/internal/modules/core/ports"
	apperrors "go-foundry/internal/shared/errors"
)

var (
	ErrViewMissing = apperrors.NotFound("view.missing", "view not found")
	ErrStaleView   = apperrors.Conflict("view.stale", "label, project or milestone missing or mismatched")
	ErrViewDenied  = apperrors.PermissionDenied("view.denied", "insufficient workspace permissions")
)

func (f TodoFilter) ValidSearchSort() bool {
	if len(strings.TrimSpace(f.Search)) > 200 || strings.ContainsRune(f.Search, 0) {
		return false
	}
	switch f.Sort {
	case "", "created_at", "-created_at", "due_at", "-due_at", "title", "-title":
		return true
	}
	return false
}

type View struct {
	ID, CreatorID, Name string
	Shared              bool
	Filters             TodoFilter
	CreatedAt           time.Time
}

type ViewPage struct {
	Items []View
	Count int
}

type ViewService interface {
	SaveView(context.Context, core.UserID, core.TenantID, string, View) (View, error)
	GetView(context.Context, core.UserID, core.TenantID, string) (View, error)
	DeleteView(context.Context, core.UserID, core.TenantID, string) error
	ListViews(context.Context, core.UserID, core.TenantID, int, int) (ViewPage, error)
	ExecuteView(context.Context, core.UserID, core.TenantID, string, int, int) (TodoPage, error)
}

type ViewRepository interface {
	GetView(context.Context, core.Access, string, bool) (View, error)
	WriteView(context.Context, core.Access, View, bool) error
	DeleteView(context.Context, core.Access, string) error
	ListViews(context.Context, core.Access, int, int) (ViewPage, error)
	LockReferences(context.Context, core.TenantID, TodoFilter) error
	LockViewMember(context.Context, core.Access) (bool, error)
}

func (f TodoFilter) ValidCombination() bool {
	return (f.AssigneeID == nil || f.Unassigned == nil || !*f.Unassigned) &&
		(f.HasDueDate == nil || *f.HasDueDate || (f.DueAfter == nil && f.DueBefore == nil)) &&
		(f.DueAfter == nil || f.DueBefore == nil || !f.DueAfter.After(*f.DueBefore))
}
