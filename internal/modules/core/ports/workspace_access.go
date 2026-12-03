package ports

import "context"

// TenantID identifies a workspace tenant boundary.
type TenantID string

// UserID identifies a provisioned global user.
type UserID string

// Permission names an authorized workspace or resource action.
type Permission string

// Access proves that ActorID was authorized to operate within TenantID.
type Access struct {
	TenantID TenantID
	ActorID  UserID
}

const (
	PermissionResourcesRead  Permission = "workspace.resources.read"
	PermissionResourcesWrite Permission = "workspace.resources.write"
)

// WorkspaceAuthorizer supplies the access check used by resource modules.
type WorkspaceAuthorizer interface {
	Require(ctx context.Context, actor UserID, tenantID TenantID, permission Permission) (Access, error)
}
