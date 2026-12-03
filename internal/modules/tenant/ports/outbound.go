package ports

import (
	"context"

	domain "golang-hexagonal-base/internal/modules/tenant/domain"
)

// TenantUnitOfWork runs a callback inside a PostgreSQL transaction bound to access.
type TenantUnitOfWork interface {
	WithinTenant(ctx context.Context, access Access, fn func(context.Context) error) error
}

// UnitOfWork runs control-plane operations atomically. Pass the context given
// to fn to every repository call that must join the transaction.
type UnitOfWork interface {
	WithinTx(ctx context.Context, fn func(ctx context.Context) error) error
}

// Repository persists and queries control-plane workspaces and memberships.
type TenantRepository interface {
	UserExists(ctx context.Context, userID UserID) (bool, error)
	CreateWorkspace(ctx context.Context, ws domain.Workspace, owner domain.Membership) error
	GetWorkspace(ctx context.Context, tenantID TenantID) (domain.Workspace, bool, error)
	LockWorkspace(ctx context.Context, tenantID TenantID) (domain.Workspace, bool, error)
	GetMembership(ctx context.Context, tenantID TenantID, userID UserID) (domain.Membership, bool, error)
	SaveMembership(ctx context.Context, membership domain.Membership) error
	UpdateMembershipRole(ctx context.Context, tenantID TenantID, userID UserID, role domain.Role) (domain.Membership, error)
	DeactivateMembership(ctx context.Context, tenantID TenantID, userID UserID) error
	SwapOwnership(ctx context.Context, tenantID TenantID, previousOwnerID, newOwnerID UserID) error
	ListCallerWorkspaces(ctx context.Context, userID UserID, page, pageSize int) ([]domain.WorkspaceMembership, error)
	CountCallerWorkspaces(ctx context.Context, userID UserID) (int, error)
	ListActiveMembers(ctx context.Context, tenantID TenantID, page, pageSize int) ([]domain.Membership, error)
	CountActiveMembers(ctx context.Context, tenantID TenantID) (int, error)
}
