package dto

import (
	"time"

	domain "golang-hexagonal-base/internal/modules/tenant/domain"
)

// WorkspaceResponse is a workspace as seen by the calling member.
type WorkspaceResponse struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Status    string    `json:"status"`
	Role      string    `json:"role"`
	CreatedAt time.Time `json:"created_at"`
}

// MemberResponse is one workspace membership.
type MemberResponse struct {
	UserID    string    `json:"user_id"`
	Role      string    `json:"role"`
	Status    string    `json:"status"`
	CreatedAt time.Time `json:"created_at"`
}

// OwnershipTransferResponse reports the result of an ownership transfer.
type OwnershipTransferResponse struct {
	WorkspaceID       string `json:"workspace_id"`
	OwnerUserID       string `json:"owner_user_id"`
	PreviousOwnerID   string `json:"previous_owner_user_id"`
	PreviousOwnerRole string `json:"previous_owner_role"`
}

// WorkspaceFromDomain maps a workspace membership to its response.
func WorkspaceFromDomain(wm domain.WorkspaceMembership) WorkspaceResponse {
	return WorkspaceResponse{
		ID:        string(wm.Workspace.ID),
		Name:      wm.Workspace.Name,
		Status:    string(wm.Workspace.Status),
		Role:      string(wm.Role),
		CreatedAt: wm.Workspace.CreatedAt,
	}
}

// MemberFromDomain maps a membership to its response.
func MemberFromDomain(m domain.Membership) MemberResponse {
	return MemberResponse{
		UserID:    string(m.UserID),
		Role:      string(m.Role),
		Status:    string(m.Status),
		CreatedAt: m.CreatedAt,
	}
}
