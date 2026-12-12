package services

import (
	"context"
	"log/slog"
	"net/mail"
	"strings"
	"time"

	"go-foundry/internal/modules/tenant/domain"
	"go-foundry/internal/modules/tenant/ports"
	"go-foundry/internal/platform/database/store"
	apperrors "go-foundry/internal/shared/errors"
	"go-foundry/internal/shared/helpers"
	"go-foundry/internal/shared/pagination"
)

type Inbox struct {
	workspace *WorkspaceApplicationService
	repo      ports.InboxRepository
	uow       *store.UnitOfWork
	clock     func() time.Time
}

func NewInbox(repo ports.InboxRepository, uow *store.UnitOfWork, clock func() time.Time, logger *slog.Logger) *Inbox {
	if logger == nil {
		logger = helpers.WithLogger()
	}
	return &Inbox{&WorkspaceApplicationService{repo: repo, uow: uow, logger: logger}, repo, uow, clock}
}

func (s *Inbox) now() time.Time { return s.clock().UTC().Truncate(time.Microsecond) }

func (s *Inbox) Invite(ctx context.Context, a ports.UserID, w ports.TenantID, email, rawRole string) (domain.Invitation, error) {
	var out domain.Invitation
	err := s.uow.UnitOfWork(ctx, func(tx context.Context) error {
		caller, e := s.workspace.authorizeOnConn(tx, a, w, domain.PermissionMembersAdd, true)
		if e != nil {
			return e
		}
		role, e := domain.ParseAssignableRole(rawRole)
		if e != nil {
			return e
		}
		if e = domain.ValidateAddMember(caller.Role, role); e != nil {
			return e
		}
		email = strings.TrimSpace(email)
		addr, e := mail.ParseAddress(email)
		if e != nil || addr.Address != email || len(email) > 254 {
			return apperrors.Invalid("invitation.email", "invalid email")
		}
		target, e := s.repo.LookupEmail(tx, email)
		if e != nil {
			return e
		}
		m, found, e := s.repo.GetMembership(tx, w, target)
		if e != nil {
			return e
		}
		if found && m.Status == domain.StatusActive {
			return domain.ErrMemberAlreadyExists
		}
		now := s.now()
		i := domain.Invitation{ID: helpers.WithIDGenerator(), TenantID: w, InviterID: a, InvitedUserID: target, Role: role, CreatedAt: now, ExpiresAt: now.Add(domain.InvitationLifetime), Status: "pending"}
		if e = s.repo.InsertInvitation(tx, i); e != nil {
			return e
		}
		out = i
		return nil
	})
	if err != nil {
		return domain.Invitation{}, err
	}
	return out, nil
}

// All transitions take the same workspace lock as AddMember before locking
// the invitation, so direct adds, removals and role changes serialize too.
func (s *Inbox) ResolveInvitation(ctx context.Context, a ports.UserID, w ports.TenantID, id, status string) (domain.Invitation, error) {
	var out domain.Invitation
	if a == "" {
		return out, domain.ErrUnauthenticated
	}
	err := s.uow.UnitOfWork(ctx, func(tx context.Context) error {
		target := a
		switch status {
		case "revoked":
			if _, e := s.workspace.authorizeOnConn(tx, a, w, domain.PermissionMembersAdd, true); e != nil {
				return e
			}
			target = ""
		case "accepted", "declined":
			ws, found, e := s.repo.LockWorkspace(tx, w)
			if e != nil {
				return e
			}
			if !found || ws.Status != domain.StatusActive {
				return domain.ErrWorkspaceNotFound
			}
		default:
			return domain.ErrInvitationClosed
		}
		i, e := s.repo.LockInvitation(tx, w, id, target)
		if e != nil {
			return e
		}
		now := s.now()
		if i.Status == status {
			out = i
			return nil
		}
		if i.EffectiveStatus(now) != "pending" {
			return domain.ErrInvitationClosed
		}
		if status == "accepted" {
			sender, ok, e := s.repo.GetMembership(tx, w, i.InviterID)
			if e != nil {
				return e
			}
			if !ok || sender.Status != domain.StatusActive || domain.ValidateAddMember(sender.Role, i.Role) != nil {
				return domain.ErrInvitationClosed
			}
			member, found, e := s.repo.GetMembership(tx, w, a)
			if e != nil {
				return e
			}
			if found && member.Status == domain.StatusActive {
				return domain.ErrMemberAlreadyExists
			}
			if !found {
				member = domain.Membership{TenantID: w, UserID: a, CreatedAt: now}
			}
			member.Role = i.Role
			member.Status = domain.StatusActive
			if e = s.repo.SaveMembership(tx, member); e != nil {
				return e
			}
		}
		i.Status = status
		if e = s.repo.FinishInvitation(tx, i, now); e != nil {
			return e
		}
		out = i
		return nil
	})
	if err != nil {
		return domain.Invitation{}, err
	}
	return out, nil
}

func (s *Inbox) ListInvitations(ctx context.Context, a ports.UserID, w ports.TenantID, p, size int) (ports.Page[domain.Invitation], error) {
	var out ports.Page[domain.Invitation]
	p, size = pagination.Normalize(p, size)
	err := s.uow.UnitOfWork(ctx, func(tx context.Context) error {
		if w != "" {
			if _, e := s.workspace.authorizeOnConn(tx, a, w, domain.PermissionMembersAdd, false); e != nil {
				return e
			}
		}
		now := s.now()
		page, e := s.repo.ListInvitations(tx, a, w, now, p, size)
		if e != nil {
			return e
		}
		for j, i := range page.Items {
			page.Items[j].Status = i.EffectiveStatus(now)
		}
		out = page
		return nil
	})
	if err != nil {
		return ports.Page[domain.Invitation]{}, err
	}
	return out, nil
}

func (s *Inbox) ListNotifications(ctx context.Context, a ports.UserID, read *bool, p, size int) (ports.Page[domain.Notification], error) {
	var out ports.Page[domain.Notification]
	p, size = pagination.Normalize(p, size)
	err := s.uow.UnitOfWork(ctx, func(tx context.Context) error {
		page, e := s.repo.ListNotifications(tx, a, read, p, size)
		if e != nil {
			return e
		}
		out = page
		return nil
	})
	if err != nil {
		return ports.Page[domain.Notification]{}, err
	}
	return out, nil
}

func (s *Inbox) MarkRead(ctx context.Context, a ports.UserID, id string) error {
	return s.uow.UnitOfWork(ctx, func(tx context.Context) error { return s.repo.MarkRead(tx, a, id, s.now()) })
}
