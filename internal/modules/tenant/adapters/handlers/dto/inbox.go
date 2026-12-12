package dto

import (
	"time"

	"go-foundry/internal/modules/tenant/domain"
)

type Invite struct {
	Email string `json:"email"`
	Role  string `json:"role"`
}

type Invitation struct {
	ID            string          `json:"id"`
	WorkspaceID   domain.TenantID `json:"workspace_id"`
	InvitedUserID domain.UserID   `json:"invited_user_id"`
	InviterID     domain.UserID   `json:"inviter_id"`
	Role          domain.Role     `json:"role"`
	Status        string          `json:"status"`
	CreatedAt     time.Time       `json:"created_at"`
	ExpiresAt     time.Time       `json:"expires_at"`
}

func InvitationResponse(i domain.Invitation) Invitation {
	return Invitation{i.ID, i.TenantID, i.InvitedUserID, i.InviterID, i.Role, i.Status, i.CreatedAt, i.ExpiresAt}
}

type Payload struct {
	ResourceID string `json:"resource_id"`
}

type Notification struct {
	ID          string     `json:"id"`
	RecipientID string     `json:"recipient_id"`
	WorkspaceID string     `json:"workspace_id"`
	Type        string     `json:"type"`
	Payload     Payload    `json:"payload"`
	CreatedAt   time.Time  `json:"created_at"`
	ReadAt      *time.Time `json:"read_at"`
}

func NotificationResponse(n domain.Notification) Notification {
	return Notification{n.ID, n.RecipientID, n.TenantID, n.Type, Payload{n.ResourceID}, n.CreatedAt, n.ReadAt}
}
