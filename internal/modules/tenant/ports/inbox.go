package ports

import (
	"context"
	"time"

	"go-foundry/internal/modules/tenant/domain"
)

type Page[T any] struct {
	Items []T
	Count int
}

type InboxService interface {
	Invite(context.Context, UserID, TenantID, string, string) (domain.Invitation, error)
	ListInvitations(context.Context, UserID, TenantID, int, int) (Page[domain.Invitation], error)
	ResolveInvitation(context.Context, UserID, TenantID, string, string) (domain.Invitation, error)
	ListNotifications(context.Context, UserID, *bool, int, int) (Page[domain.Notification], error)
	MarkRead(context.Context, UserID, string) error
}

type InboxRepository interface {
	TenantRepository
	LookupEmail(context.Context, string) (UserID, error)
	InsertInvitation(context.Context, domain.Invitation) error
	LockInvitation(context.Context, TenantID, string, UserID) (domain.Invitation, error)
	FinishInvitation(context.Context, domain.Invitation, time.Time) error
	ListInvitations(context.Context, UserID, TenantID, time.Time, int, int) (Page[domain.Invitation], error)
	ListNotifications(context.Context, UserID, *bool, int, int) (Page[domain.Notification], error)
	MarkRead(context.Context, UserID, string, time.Time) error
}
