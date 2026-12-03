package services

import (
	"context"

	"github.com/samber/mo"
	domain "golang-hexagonal-base/internal/modules/tenant/domain"
	"golang-hexagonal-base/internal/modules/tenant/ports"
	apperrors "golang-hexagonal-base/internal/shared/errors"
	"golang-hexagonal-base/internal/shared/helpers"
	"golang-hexagonal-base/internal/shared/pagination"
	"golang-hexagonal-base/internal/shared/serviceopt"
	"golang-hexagonal-base/internal/shared/transaction"
)

// ServiceOption customizes optional Service dependencies for deterministic tests.
// It is the shared serviceopt.Option, re-exported so existing callers keep compiling.
type ServiceOption = serviceopt.Option

// Re-exports of the shared options (clock, workspace ID generator, audit logger).
var (
	WithClock       = serviceopt.WithClock
	WithIDGenerator = serviceopt.WithIDGenerator
	WithLogger      = serviceopt.WithLogger
)

var _ ports.WorkspaceService = (*Service)(nil)

// Service implements workspace authorization, discovery, and membership lifecycle rules.
type Service struct {
	repo ports.TenantRepository
	uow  ports.UnitOfWork
	deps serviceopt.Deps
}

// NewService constructs a tenant application service.
func NewService(repo ports.TenantRepository, uow ports.UnitOfWork, opts ...ServiceOption) ports.WorkspaceService {
	s := &Service{
		repo: repo,
		uow:  uow,
		deps: serviceopt.Apply(opts...),
	}
	return s
}

// EnsureProvisionedUser verifies that actor corresponds to an existing global user.
func (s *Service) EnsureProvisionedUser(ctx context.Context, actor ports.UserID) error {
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
func (s *Service) Require(ctx context.Context, actor ports.UserID, tenantID ports.TenantID, permission ports.Permission) (ports.Access, error) {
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

func (s *Service) authorizeOnConn(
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
func (s *Service) CreateWorkspace(ctx context.Context, actor ports.UserID, name string) mo.Result[domain.WorkspaceMembership] {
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
	now := s.deps.Now().UTC()
	ws, err := domain.NewWorkspace(ports.TenantID(s.deps.NewID()), name, now)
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
	return mo.TupleToResult(transaction.Do(ctx, s.uow, func(txCtx context.Context) (domain.WorkspaceMembership, error) {
		if err := s.repo.CreateWorkspace(txCtx, ws, owner); err != nil {
			return domain.WorkspaceMembership{}, err
		}
		return domain.WorkspaceMembership{Workspace: ws, Role: domain.RoleOwner}, nil
	}))
}

// ListWorkspaces returns the caller's active workspaces and role in each.
func (s *Service) ListWorkspaces(ctx context.Context, actor ports.UserID, page, pageSize int) mo.Result[ports.WorkspaceListPage] {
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
	return mo.TupleToResult(transaction.Do(ctx, s.uow, func(txCtx context.Context) (ports.WorkspaceListPage, error) {
		items, err := s.repo.ListCallerWorkspaces(txCtx, parsedActor, page, pageSize)
		if err != nil {
			return ports.WorkspaceListPage{}, err
		}
		count, err := s.repo.CountCallerWorkspaces(txCtx, parsedActor)
		if err != nil {
			return ports.WorkspaceListPage{}, err
		}
		return ports.WorkspaceListPage{Items: items, Count: count}, nil
	}))
}

// ListMembers returns active members and roles for an active workspace member.
func (s *Service) ListMembers(ctx context.Context, actor ports.UserID, tenantID ports.TenantID, page, pageSize int) mo.Result[ports.MemberListPage] {
	if err := ctx.Err(); err != nil {
		return mo.Err[ports.MemberListPage](err)
	}
	access, err := s.Require(ctx, actor, tenantID, domain.PermissionMembersRead)
	if err != nil {
		return mo.Err[ports.MemberListPage](err)
	}
	page, pageSize = pagination.Normalize(page, pageSize)
	return mo.TupleToResult(transaction.Do(ctx, s.uow, func(txCtx context.Context) (ports.MemberListPage, error) {
		if _, err := s.authorizeOnConn(txCtx, access.ActorID, access.TenantID, domain.PermissionMembersRead, false); err != nil {
			return ports.MemberListPage{}, err
		}
		items, err := s.repo.ListActiveMembers(txCtx, access.TenantID, page, pageSize)
		if err != nil {
			return ports.MemberListPage{}, err
		}
		count, err := s.repo.CountActiveMembers(txCtx, access.TenantID)
		if err != nil {
			return ports.MemberListPage{}, err
		}
		return ports.MemberListPage{Items: items, Count: count}, nil
	}))
}

// AddMember adds or reactivates a user's workspace membership while locking the workspace row.
func (s *Service) AddMember(ctx context.Context, actor ports.UserID, tenantID ports.TenantID, input ports.AddMemberInput) mo.Result[domain.Membership] {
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

	return mo.TupleToResult(transaction.Do(ctx, s.uow, func(txCtx context.Context) (domain.Membership, error) {
		caller, err := s.authorizeOnConn(txCtx, parsedActor, parsedTenant, domain.PermissionMembersAdd, true)
		if err != nil {
			return domain.Membership{}, err
		}
		targetUserID, err := domain.ParseUserID(string(input.TargetUserID))
		if err != nil {
			return domain.Membership{}, err
		}
		targetRole, err := domain.ParseAssignableRole(input.Role)
		if err != nil {
			return domain.Membership{}, err
		}
		if err := domain.ValidateAddMember(caller.Role, targetRole); err != nil {
			if apperrors.Is(err, domain.ErrPermissionDenied) {
				s.logDenial(txCtx, parsedActor, parsedTenant, "workspace.members.add.role_restriction", "permission_denied")
			}
			return domain.Membership{}, err
		}
		userExists, err := s.repo.UserExists(txCtx, targetUserID)
		if err != nil {
			return domain.Membership{}, err
		}
		if !userExists {
			return domain.Membership{}, domain.ErrUserNotFound
		}
		existing, found, err := s.repo.GetMembership(txCtx, parsedTenant, targetUserID)
		if err != nil {
			return domain.Membership{}, err
		}
		if found && existing.Status == domain.StatusActive {
			return domain.Membership{}, domain.ErrMemberAlreadyExists
		}
		createdAt := s.deps.Now().UTC()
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
			return domain.Membership{}, err
		}
		return member, nil
	}))
}

// ChangeMemberRole updates an active non-owner member's role under a workspace row lock.
func (s *Service) ChangeMemberRole(ctx context.Context, actor ports.UserID, tenantID ports.TenantID, targetUserID ports.UserID, role string) mo.Result[domain.Membership] {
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

	return mo.TupleToResult(transaction.Do(ctx, s.uow, func(txCtx context.Context) (domain.Membership, error) {
		caller, err := s.authorizeOnConn(txCtx, parsedActor, parsedTenant, domain.PermissionMembersChangeRole, true)
		if err != nil {
			return domain.Membership{}, err
		}
		newRole, err := domain.ParseAssignableRole(role)
		if err != nil {
			return domain.Membership{}, err
		}
		target, found, err := s.repo.GetMembership(txCtx, parsedTenant, parsedTarget)
		if err != nil {
			return domain.Membership{}, err
		}
		if err := domain.ValidateRoleChange(caller.Role, target, found, newRole); err != nil {
			if apperrors.Is(err, domain.ErrPermissionDenied) {
				s.logDenial(txCtx, parsedActor, parsedTenant, string(domain.PermissionMembersChangeRole), "permission_denied")
			}
			return domain.Membership{}, err
		}
		return s.repo.UpdateMembershipRole(txCtx, parsedTenant, parsedTarget, newRole)
	}))
}

// RemoveMember deactivates a workspace membership under a workspace row lock.
func (s *Service) RemoveMember(ctx context.Context, actor ports.UserID, tenantID ports.TenantID, targetUserID ports.UserID) mo.Result[struct{}] {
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

	return mo.TupleToResult(transaction.Do(ctx, s.uow, func(txCtx context.Context) (struct{}, error) {
		caller, err := s.authorizeOnConn(txCtx, parsedActor, parsedTenant, domain.PermissionMembersRemove, true)
		if err != nil {
			return struct{}{}, err
		}
		target, found, err := s.repo.GetMembership(txCtx, parsedTenant, parsedTarget)
		if err != nil {
			return struct{}{}, err
		}
		if err := domain.ValidateRemoval(caller.Role, target, found); err != nil {
			if apperrors.Is(err, domain.ErrPermissionDenied) {
				s.logDenial(txCtx, parsedActor, parsedTenant, string(domain.PermissionMembersRemove), "permission_denied")
			}
			return struct{}{}, err
		}
		if err := s.repo.DeactivateMembership(txCtx, parsedTenant, parsedTarget); err != nil {
			return struct{}{}, err
		}
		return struct{}{}, nil
	}))
}

// TransferOwnership atomically demotes the current owner to admin and promotes
// an active member or admin to owner under a workspace row lock.
func (s *Service) TransferOwnership(ctx context.Context, actor ports.UserID, tenantID ports.TenantID, newOwnerID ports.UserID) mo.Result[domain.OwnershipTransfer] {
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

	return mo.TupleToResult(transaction.Do(ctx, s.uow, func(txCtx context.Context) (domain.OwnershipTransfer, error) {
		caller, err := s.authorizeOnConn(txCtx, parsedActor, parsedTenant, domain.PermissionOwnershipTransfer, true)
		if err != nil {
			return domain.OwnershipTransfer{}, err
		}
		parsedTarget, err := domain.ParseUserID(string(newOwnerID))
		if err != nil {
			return domain.OwnershipTransfer{}, err
		}
		target, found, err := s.repo.GetMembership(txCtx, parsedTenant, parsedTarget)
		if err != nil {
			return domain.OwnershipTransfer{}, err
		}
		if err := domain.ValidateOwnershipTransfer(parsedActor, caller.Role, parsedTarget, target, found); err != nil {
			if apperrors.Is(err, domain.ErrPermissionDenied) {
				s.logDenial(txCtx, parsedActor, parsedTenant, string(domain.PermissionOwnershipTransfer), "permission_denied")
			}
			return domain.OwnershipTransfer{}, err
		}
		if err := s.repo.SwapOwnership(txCtx, parsedTenant, parsedActor, parsedTarget); err != nil {
			return domain.OwnershipTransfer{}, err
		}
		return domain.OwnershipTransfer{
			TenantID:          parsedTenant,
			NewOwnerID:        parsedTarget,
			PreviousOwnerID:   parsedActor,
			PreviousOwnerRole: domain.RoleAdmin,
		}, nil
	}))
}

func (s *Service) logDenial(ctx context.Context, actor ports.UserID, tenantID ports.TenantID, action, outcome string) {
	if s.deps.Logger == nil {
		return
	}
	s.deps.Logger.WarnContext(ctx, "tenant access denied",
		"correlation_id", helpers.CorrelationID(ctx),
		"actor_id", string(actor),
		"tenant_id", string(tenantID),
		"action", action,
		"outcome", outcome,
	)
}
