package ports

import domain "golang-hexagonal-base/internal/modules/tenant/domain"

// Re-export tenant identifiers used by the module's port contracts.
type (
	TenantID   = domain.TenantID
	UserID     = domain.UserID
	Permission = domain.Permission
	Access     = domain.Access
)

// WorkspaceListPage pairs one page of caller workspaces with the scoped total count.
type WorkspaceListPage struct {
	Items []domain.WorkspaceMembership
	Count int
}

// MemberListPage pairs one page of active workspace members with the scoped total count.
type MemberListPage struct {
	Items []domain.Membership
	Count int
}

// AddMemberInput carries the fields for adding or reactivating a workspace member.
type AddMemberInput struct {
	TargetUserID UserID
	Role         string
}
