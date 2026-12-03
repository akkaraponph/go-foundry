// Package dto holds the HTTP request and response shapes for the tenant
// handlers, and the mappers from domain values to responses.
//
// Request fields are pointers so a handler can tell an omitted field from an
// empty one. Validation and error mapping stay in the handlers and services.
package dto

// CreateWorkspaceRequest is the body of POST /workspaces.
type CreateWorkspaceRequest struct {
	Name *string `json:"name"`
}

// AddMemberRequest is the body of POST /workspaces/:id/members.
type AddMemberRequest struct {
	UserID *string `json:"user_id"`
	Role   *string `json:"role"`
}

// ChangeRoleRequest is the body of a member role change.
type ChangeRoleRequest struct {
	Role *string `json:"role"`
}

// TransferOwnershipRequest is the body of an ownership transfer.
type TransferOwnershipRequest struct {
	UserID *string `json:"user_id"`
}
