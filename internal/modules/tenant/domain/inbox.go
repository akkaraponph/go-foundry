package domain

import (
	"time"

	apperrors "go-foundry/internal/shared/errors"
)

const InvitationLifetime = 7 * 24 * time.Hour

var (
	ErrInvitationMissing   = apperrors.NotFound("invitation.missing", "invitation not found")
	ErrInvitationClosed    = apperrors.Conflict("invitation.closed", "invitation expired or already resolved")
	ErrPending             = apperrors.Conflict("invitation.pending", "pending invitation already exists")
	ErrNotificationMissing = apperrors.NotFound("notification.missing", "notification not found")
)

type Invitation struct {
	ID                       string
	TenantID                 TenantID
	InvitedUserID, InviterID UserID
	Role                     Role
	Status                   string
	CreatedAt, ExpiresAt     time.Time
}

func (i Invitation) EffectiveStatus(now time.Time) string {
	if i.Status == "pending" && !now.Before(i.ExpiresAt) {
		return "expired"
	}
	return i.Status
}

type Notification struct {
	ID, RecipientID, TenantID, Type, ResourceID string
	CreatedAt                                   time.Time
	ReadAt                                      *time.Time
}
