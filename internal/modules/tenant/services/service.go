package services

import (
	"context"
	"log/slog"

	domain "go-foundry/internal/modules/tenant/domain"
	"go-foundry/internal/modules/tenant/ports"
	"go-foundry/internal/platform/database/store"
	apperrors "go-foundry/internal/shared/errors"
	"go-foundry/internal/shared/helpers"
	"go-foundry/internal/shared/pagination"

	"github.com/samber/mo"
)

var _ ports.WorkspaceService = (*WorkspaceApplicationService)(nil)

// WorkspaceApplicationService implements workspace authorization, discovery, and membership lifecycle rules.
type WorkspaceApplicationService struct {
	repo    ports.TenantRepository
	uow     *store.UnitOfWork
	cleanup ports.MemberRemovalCleanup
	logger  *slog.Logger
}

// NewWorkspaceApplicationService constructs a tenant application service.
func NewWorkspaceApplicationService(repo ports.TenantRepository, uow *store.UnitOfWork, logger ...*slog.Logger) ports.WorkspaceService {
	return NewWorkspaceApplicationServiceWithCleanup(repo, uow, nil, logger...)
}

// NewWorkspaceApplicationServiceWithCleanup constructs a tenant application
// service that runs cleanup inside the member-removal transaction.
func NewWorkspaceApplicationServiceWithCleanup(
	repo ports.TenantRepository,
	uow *store.UnitOfWork,
	cleanup ports.MemberRemovalCleanup,
	logger ...*slog.Logger,
) ports.WorkspaceService {
	log := helpers.WithLogger()
	if len(logger) > 0 && logger[0] != nil {
		log = logger[0]
	}
	s := &WorkspaceApplicationService{
		repo:    repo,
		uow:     uow,
		cleanup: cleanup,
		logger:  log,
	}
	return s
}

// EnsureProvisionedUser verifies that actor corresponds to an existing global user.
func (s *WorkspaceApplicationService) EnsureProvisionedUser(ctx context.Context, actor ports.UserID) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	parsedActor, err := domain.ParseUserID(string(actor))
	if err != nil {
		s.logDenial(ctx, actor, "", "authenticate", "invalid_actor")
		return domain.ErrUnauthenticated
	}
	exists, err := s.repo.UserExists(ctx, parsedActor)
	if err != nil {
		return err
	}
	if !exists {
		s.logDenial(ctx, parsedActor, "", "authenticate", "unknown_subject")
		return domain.ErrUnauthenticated
	}
	return nil
}

// Require verifies that actor is a provisioned global user, tenant is active,
// actor holds an active membership in tenant, and the membership role grants permission.
func (s *WorkspaceApplicationService) Require(ctx context.Context, actor ports.UserID, tenantID ports.TenantID, permission ports.Permission) (ports.Access, error) {
	if err := ctx.Err(); err != nil {
		return ports.Access{}, err
	}
	if !domain.IsValidPermission(permission) {
		return ports.Access{}, domain.ErrInvalidPermission
	}
	parsedActor, err := domain.ParseUserID(string(actor))
	if err != nil {
		s.logDenial(ctx, actor, tenantID, string(permission), "unauthenticated")
		return ports.Access{}, domain.ErrUnauthenticated
	}
	if err := s.EnsureProvisionedUser(ctx, parsedActor); err != nil {
		return ports.Access{}, err
	}
	parsedTenant, err := domain.ParseTenantID(string(tenantID))
	if err != nil {
		return ports.Access{}, err
	}
	_, err = s.authorizeOnConn(ctx, parsedActor, parsedTenant, permission, false)
	if err != nil {
		return ports.Access{}, err
	}
	return ports.Access{TenantID: parsedTenant, ActorID: parsedActor}, nil
}

func (s *WorkspaceApplicationService) authorizeOnConn(
	ctx context.Context,
	actor ports.UserID,
	tenantID ports.TenantID,
	permission ports.Permission,
	lockWorkspace bool,
) (domain.Membership, error) {
	var (
		ws    domain.Workspace
		found bool
		err   error
	)
	if lockWorkspace {
		ws, found, err = s.repo.LockWorkspace(ctx, tenantID)
	} else {
		ws, found, err = s.repo.GetWorkspace(ctx, tenantID)
	}
	if err != nil {
		return domain.Membership{}, err
	}
	if !found || ws.Status != domain.StatusActive {
		s.logDenial(ctx, actor, tenantID, string(permission), "workspace_unavailable")
		return domain.Membership{}, domain.ErrWorkspaceNotFound
	}
	membership, mFound, err := s.repo.GetMembership(ctx, tenantID, actor)
	if err != nil {
		return domain.Membership{}, err
	}
	if !mFound || membership.Status != domain.StatusActive {
		s.logDenial(ctx, actor, tenantID, string(permission), "membership_unavailable")
		return domain.Membership{}, domain.ErrWorkspaceNotFound
	}
	if !domain.HasPermission(membership.Role, permission) {
		s.logDenial(ctx, actor, tenantID, string(permission), "permission_denied")
		return domain.Membership{}, domain.ErrPermissionDenied
	}
	return membership, nil
}

// CreateWorkspace creates a workspace and assigns actor as its active owner atomically.
func (s *WorkspaceApplicationService) CreateWorkspace(ctx context.Context, actor ports.UserID, name string) mo.Result[domain.WorkspaceMembership] {
	if err := ctx.Err(); err != nil {
		return mo.Err[domain.WorkspaceMembership](err)
	}
	parsedActor, err := domain.ParseUserID(string(actor))
	if err != nil {
		s.logDenial(ctx, actor, "", "workspace.create", "unauthenticated")
		return mo.Err[domain.WorkspaceMembership](domain.ErrUnauthenticated)
	}
	if err := s.EnsureProvisionedUser(ctx, parsedActor); err != nil {
		return mo.Err[domain.WorkspaceMembership](err)
	}
	now := helpers.WithClock().UTC()
	ws, err := domain.NewWorkspace(ports.TenantID(helpers.WithIDGenerator()), name, now)
	if err != nil {
		return mo.Err[domain.WorkspaceMembership](err)
	}
	owner := domain.Membership{
		TenantID:  ws.ID,
		UserID:    parsedActor,
		Role:      domain.RoleOwner,
		Status:    domain.StatusActive,
		CreatedAt: now,
	}
	var out domain.WorkspaceMembership
	if err := s.uow.UnitOfWork(ctx, func(txCtx context.Context) error {
		if err := s.repo.CreateWorkspace(txCtx, ws, owner); err != nil {
			return err
		}
		out = domain.WorkspaceMembership{Workspace: ws, Role: domain.RoleOwner}
		return nil
	}); err != nil {
		return mo.Err[domain.WorkspaceMembership](err)
	}
	return mo.Ok(out)
}

// ListWorkspaces returns the caller's active workspaces and role in each.
func (s *WorkspaceApplicationService) ListWorkspaces(ctx context.Context, actor ports.UserID, page, pageSize int) mo.Result[ports.WorkspaceListPage] {
	if err := ctx.Err(); err != nil {
		return mo.Err[ports.WorkspaceListPage](err)
	}
	parsedActor, err := domain.ParseUserID(string(actor))
	if err != nil {
		s.logDenial(ctx, actor, "", "workspace.list", "unauthenticated")
		return mo.Err[ports.WorkspaceListPage](domain.ErrUnauthenticated)
	}
	if err := s.EnsureProvisionedUser(ctx, parsedActor); err != nil {
		return mo.Err[ports.WorkspaceListPage](err)
	}
	page, pageSize = pagination.Normalize(page, pageSize)
	var out ports.WorkspaceListPage
	if err := s.uow.UnitOfWork(ctx, func(txCtx context.Context) error {
		items, err := s.repo.ListCallerWorkspaces(txCtx, parsedActor, page, pageSize)
		if err != nil {
			return err
		}
		count, err := s.repo.CountCallerWorkspaces(txCtx, parsedActor)
		if err != nil {
			return err
		}
		out = ports.WorkspaceListPage{Items: items, Count: count}
		return nil
	}); err != nil {
		return mo.Err[ports.WorkspaceListPage](err)
	}
	return mo.Ok(out)
}

// ListMembers returns active members and roles for an active workspace member.
func (s *WorkspaceApplicationService) ListMembers(ctx context.Context, actor ports.UserID, tenantID ports.TenantID, page, pageSize int) mo.Result[ports.MemberListPage] {
	if err := ctx.Err(); err != nil {
		return mo.Err[ports.MemberListPage](err)
	}
	access, err := s.Require(ctx, actor, tenantID, domain.PermissionMembersRead)
	if err != nil {
		return mo.Err[ports.MemberListPage](err)
	}
	page, pageSize = pagination.Normalize(page, pageSize)
	var out ports.MemberListPage
	if err := s.uow.UnitOfWork(ctx, func(txCtx context.Context) error {
		if _, err := s.authorizeOnConn(txCtx, access.ActorID, access.TenantID, domain.PermissionMembersRead, false); err != nil {
			return err
		}
		items, err := s.repo.ListActiveMembers(txCtx, access.TenantID, page, pageSize)
		if err != nil {
			return err
		}
		count, err := s.repo.CountActiveMembers(txCtx, access.TenantID)
		if err != nil {
			return err
		}
		out = ports.MemberListPage{Items: items, Count: count}
		return nil
	}); err != nil {
		return mo.Err[ports.MemberListPage](err)
	}
	return mo.Ok(out)
}

// AddMember adds or reactivates a user's workspace membership while locking the workspace row.
func (s *WorkspaceApplicationService) AddMember(ctx context.Context, actor ports.UserID, tenantID ports.TenantID, input ports.AddMemberInput) mo.Result[domain.Membership] {
	if err := ctx.Err(); err != nil {
		return mo.Err[domain.Membership](err)
	}
	parsedActor, err := domain.ParseUserID(string(actor))
	if err != nil {
		s.logDenial(ctx, actor, tenantID, string(domain.PermissionMembersAdd), "unauthenticated")
		return mo.Err[domain.Membership](domain.ErrUnauthenticated)
	}
	if err := s.EnsureProvisionedUser(ctx, parsedActor); err != nil {
		return mo.Err[domain.Membership](err)
	}
	parsedTenant, err := domain.ParseTenantID(string(tenantID))
	if err != nil {
		return mo.Err[domain.Membership](err)
	}

	var out domain.Membership
	if err := s.uow.UnitOfWork(ctx, func(txCtx context.Context) error {
		caller, err := s.authorizeOnConn(txCtx, parsedActor, parsedTenant, domain.PermissionMembersAdd, true)
		if err != nil {
			return err
		}
		targetUserID, err := domain.ParseUserID(string(input.TargetUserID))
		if err != nil {
			return err
		}
		targetRole, err := domain.ParseAssignableRole(input.Role)
		if err != nil {
			return err
		}
		if err := domain.ValidateAddMember(caller.Role, targetRole); err != nil {
			if apperrors.Is(err, domain.ErrPermissionDenied) {
				s.logDenial(txCtx, parsedActor, parsedTenant, "workspace.members.add.role_restriction", "permission_denied")
			}
			return err
		}
		userExists, err := s.repo.UserExists(txCtx, targetUserID)
		if err != nil {
			return err
		}
		if !userExists {
			return domain.ErrUserNotFound
		}
		existing, found, err := s.repo.GetMembership(txCtx, parsedTenant, targetUserID)
		if err != nil {
			return err
		}
		if found && existing.Status == domain.StatusActive {
			return domain.ErrMemberAlreadyExists
		}
		createdAt := helpers.WithClock().UTC()
		if found {
			createdAt = existing.CreatedAt
		}
		member := domain.Membership{
			TenantID:  parsedTenant,
			UserID:    targetUserID,
			Role:      targetRole,
			Status:    domain.StatusActive,
			CreatedAt: createdAt,
		}
		if err := s.repo.SaveMembership(txCtx, member); err != nil {
			return err
		}
		out = member
		return nil
	}); err != nil {
		return mo.Err[domain.Membership](err)
	}
	return mo.Ok(out)
}

// ChangeMemberRole updates an active non-owner member's role under a workspace row lock.
func (s *WorkspaceApplicationService) ChangeMemberRole(ctx context.Context, actor ports.UserID, tenantID ports.TenantID, targetUserID ports.UserID, role string) mo.Result[domain.Membership] {
	if err := ctx.Err(); err != nil {
		return mo.Err[domain.Membership](err)
	}
	parsedActor, err := domain.ParseUserID(string(actor))
	if err != nil {
		s.logDenial(ctx, actor, tenantID, string(domain.PermissionMembersChangeRole), "unauthenticated")
		return mo.Err[domain.Membership](domain.ErrUnauthenticated)
	}
	if err := s.EnsureProvisionedUser(ctx, parsedActor); err != nil {
		return mo.Err[domain.Membership](err)
	}
	parsedTenant, err := domain.ParseTenantID(string(tenantID))
	if err != nil {
		return mo.Err[domain.Membership](err)
	}
	parsedTarget, err := domain.ParseUserID(string(targetUserID))
	if err != nil {
		return mo.Err[domain.Membership](err)
	}

	var out domain.Membership
	if err := s.uow.UnitOfWork(ctx, func(txCtx context.Context) error {
		caller, err := s.authorizeOnConn(txCtx, parsedActor, parsedTenant, domain.PermissionMembersChangeRole, true)
		if err != nil {
			return err
		}
		newRole, err := domain.ParseAssignableRole(role)
		if err != nil {
			return err
		}
		target, found, err := s.repo.GetMembership(txCtx, parsedTenant, parsedTarget)
		if err != nil {
			return err
		}
		if err := domain.ValidateRoleChange(caller.Role, target, found, newRole); err != nil {
			if apperrors.Is(err, domain.ErrPermissionDenied) {
				s.logDenial(txCtx, parsedActor, parsedTenant, string(domain.PermissionMembersChangeRole), "permission_denied")
			}
			return err
		}
		updated, err := s.repo.UpdateMembershipRole(txCtx, parsedTenant, parsedTarget, newRole)
		if err != nil {
			return err
		}
		out = updated
		return nil
	}); err != nil {
		return mo.Err[domain.Membership](err)
	}
	return mo.Ok(out)
}

// RemoveMember deactivates a workspace membership under a workspace row lock.
func (s *WorkspaceApplicationService) RemoveMember(ctx context.Context, actor ports.UserID, tenantID ports.TenantID, targetUserID ports.UserID) mo.Result[struct{}] {
	if err := ctx.Err(); err != nil {
		return mo.Err[struct{}](err)
	}
	parsedActor, err := domain.ParseUserID(string(actor))
	if err != nil {
		s.logDenial(ctx, actor, tenantID, string(domain.PermissionMembersRemove), "unauthenticated")
		return mo.Err[struct{}](domain.ErrUnauthenticated)
	}
	if err := s.EnsureProvisionedUser(ctx, parsedActor); err != nil {
		return mo.Err[struct{}](err)
	}
	parsedTenant, err := domain.ParseTenantID(string(tenantID))
	if err != nil {
		return mo.Err[struct{}](err)
	}
	parsedTarget, err := domain.ParseUserID(string(targetUserID))
	if err != nil {
		return mo.Err[struct{}](err)
	}

	if err := store.Retry(ctx, func(retryCtx context.Context) error {
		return s.uow.UnitOfWork(retryCtx, func(txCtx context.Context) error {
			caller, err := s.authorizeOnConn(txCtx, parsedActor, parsedTenant, domain.PermissionMembersRemove, true)
			if err != nil {
				return err
			}
			target, found, err := s.repo.GetMembership(txCtx, parsedTenant, parsedTarget)
			if err != nil {
				return err
			}
			if err := domain.ValidateRemoval(caller.Role, target, found); err != nil {
				if apperrors.Is(err, domain.ErrPermissionDenied) {
					s.logDenial(txCtx, parsedActor, parsedTenant, string(domain.PermissionMembersRemove), "permission_denied")
				}
				return err
			}
			if err := s.repo.DeactivateMembership(txCtx, parsedTenant, parsedTarget); err != nil {
				return err
			}
			if s.cleanup != nil {
				scopedCtx, err := helpers.BindTenant(txCtx, s.uow, ports.Access{TenantID: parsedTenant, ActorID: parsedActor})
				if err != nil {
					return err
				}
				if err := s.cleanup.UnassignMemberTodos(scopedCtx, parsedTenant, parsedTarget); err != nil {
					return err
				}
			}
			return nil
		})
	}); err != nil {
		return mo.Err[struct{}](err)
	}
	return mo.Ok(struct{}{})
}

// TransferOwnership atomically demotes the current owner to admin and promotes
// an active member or admin to owner under a workspace row lock.
func (s *WorkspaceApplicationService) TransferOwnership(ctx context.Context, actor ports.UserID, tenantID ports.TenantID, newOwnerID ports.UserID) mo.Result[domain.OwnershipTransfer] {
	if err := ctx.Err(); err != nil {
		return mo.Err[domain.OwnershipTransfer](err)
	}
	parsedActor, err := domain.ParseUserID(string(actor))
	if err != nil {
		s.logDenial(ctx, actor, tenantID, string(domain.PermissionOwnershipTransfer), "unauthenticated")
		return mo.Err[domain.OwnershipTransfer](domain.ErrUnauthenticated)
	}
	if err := s.EnsureProvisionedUser(ctx, parsedActor); err != nil {
		return mo.Err[domain.OwnershipTransfer](err)
	}
	parsedTenant, err := domain.ParseTenantID(string(tenantID))
	if err != nil {
		return mo.Err[domain.OwnershipTransfer](err)
	}

	var out domain.OwnershipTransfer
	if err := s.uow.UnitOfWork(ctx, func(txCtx context.Context) error {
		caller, err := s.authorizeOnConn(txCtx, parsedActor, parsedTenant, domain.PermissionOwnershipTransfer, true)
		if err != nil {
			return err
		}
		parsedTarget, err := domain.ParseUserID(string(newOwnerID))
		if err != nil {
			return err
		}
		target, found, err := s.repo.GetMembership(txCtx, parsedTenant, parsedTarget)
		if err != nil {
			return err
		}
		if err := domain.ValidateOwnershipTransfer(parsedActor, caller.Role, parsedTarget, target, found); err != nil {
			if apperrors.Is(err, domain.ErrPermissionDenied) {
				s.logDenial(txCtx, parsedActor, parsedTenant, string(domain.PermissionOwnershipTransfer), "permission_denied")
			}
			return err
		}
		if err := s.repo.SwapOwnership(txCtx, parsedTenant, parsedActor, parsedTarget); err != nil {
			return err
		}
		transfer := domain.OwnershipTransfer{
			TenantID:          parsedTenant,
			NewOwnerID:        parsedTarget,
			PreviousOwnerID:   parsedActor,
			PreviousOwnerRole: domain.RoleAdmin,
		}
		out = transfer
		return nil
	}); err != nil {
		return mo.Err[domain.OwnershipTransfer](err)
	}
	return mo.Ok(out)
}

func (s *WorkspaceApplicationService) logDenial(ctx context.Context, actor ports.UserID, tenantID ports.TenantID, action, outcome string) {
	s.logger.WarnContext(ctx, "tenant access denied",
		"correlation_id", helpers.CorrelationID(ctx),
		"actor_id", string(actor),
		"tenant_id", string(tenantID),
		"action", action,
		"outcome", outcome,
	)
}
