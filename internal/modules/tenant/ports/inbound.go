package ports

import (
	"context"

	"github.com/samber/mo"
	domain "golang-hexagonal-base/internal/modules/tenant/domain"
)

// Authorizer exposes tenant access checks to resource modules and adapters.
type Authorizer interface {
	Require(ctx context.Context, actor UserID, tenant TenantID, permission Permission) (Access, error)
}

// WorkspaceService exposes workspace and membership use cases to driving adapters.
type WorkspaceService interface {
	Authorizer
	EnsureProvisionedUser(ctx context.Context, actor UserID) error
	CreateWorkspace(ctx context.Context, actor UserID, name string) mo.Result[domain.WorkspaceMembership]
	ListWorkspaces(ctx context.Context, actor UserID, page, pageSize int) mo.Result[WorkspaceListPage]
	ListMembers(ctx context.Context, actor UserID, tenantID TenantID, page, pageSize int) mo.Result[MemberListPage]
	AddMember(ctx context.Context, actor UserID, tenantID TenantID, input AddMemberInput) mo.Result[domain.Membership]
	ChangeMemberRole(ctx context.Context, actor UserID, tenantID TenantID, targetUserID UserID, role string) mo.Result[domain.Membership]
	RemoveMember(ctx context.Context, actor UserID, tenantID TenantID, targetUserID UserID) mo.Result[struct{}]
	TransferOwnership(ctx context.Context, actor UserID, tenantID TenantID, newOwnerID UserID) mo.Result[domain.OwnershipTransfer]
}
