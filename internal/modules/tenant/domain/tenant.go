package domain

import (
	"strings"
	"time"
	"unicode/utf8"

	apperrors "golang-hexagonal-base/internal/shared/errors"
)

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
	PermissionMembersRead       Permission = "workspace.members.read"
	PermissionMembersAdd        Permission = "workspace.members.add"
	PermissionMembersChangeRole Permission = "workspace.members.change_role"
	PermissionMembersRemove     Permission = "workspace.members.remove"
	PermissionOwnershipTransfer Permission = "workspace.ownership.transfer"
	PermissionResourcesRead     Permission = "workspace.resources.read"
	PermissionResourcesWrite    Permission = "workspace.resources.write"
)

// Role is a member's single role within a workspace.
type Role string

const (
	RoleOwner  Role = "owner"
	RoleAdmin  Role = "admin"
	RoleMember Role = "member"
)

// Status describes whether a workspace or membership is active.
type Status string

const (
	StatusActive   Status = "active"
	StatusInactive Status = "inactive"
)

const MaxWorkspaceNameRunes = 100

var (
	ErrUnauthenticated      = apperrors.Unauthenticated("auth.unauthenticated", "authentication required")
	ErrWorkspaceNotFound    = apperrors.NotFound("workspace.not_found", "workspace not found")
	ErrMemberNotFound       = apperrors.NotFound("workspace.member_not_found", "workspace member not found")
	ErrUserNotFound         = apperrors.NotFound("workspace.user_not_found", "user not found")
	ErrPermissionDenied     = apperrors.PermissionDenied("workspace.permission_denied", "insufficient workspace permissions")
	ErrMemberAlreadyExists  = apperrors.Conflict("workspace.member_exists", "user is already an active workspace member")
	ErrOwnerRoleConflict    = apperrors.Conflict("workspace.owner_conflict", "workspace owner cannot be modified by this operation")
	ErrSelfTransferConflict = apperrors.Conflict("workspace.self_transfer", "ownership cannot be transferred to the current owner")
	ErrInvalidWorkspaceID   = apperrors.Invalid("workspace.invalid_id", "invalid workspace id")
	ErrInvalidUserID        = apperrors.Invalid("workspace.invalid_user_id", "invalid user id")
	ErrInvalidWorkspaceName = apperrors.Invalid("workspace.invalid_name", "workspace name must be 1 to 100 characters")
	ErrInvalidRole          = apperrors.Invalid("workspace.invalid_role", "role must be admin or member")
	ErrInvalidPermission    = apperrors.Invalid("workspace.invalid_permission", "invalid workspace permission")
)

// Workspace is a tenant boundary owned by one active owner.
type Workspace struct {
	ID        TenantID
	Name      string
	Status    Status
	CreatedAt time.Time
}

// Membership records a user's role and lifecycle status in a workspace.
type Membership struct {
	TenantID  TenantID
	UserID    UserID
	Role      Role
	Status    Status
	CreatedAt time.Time
}

// WorkspaceMembership pairs an active workspace with the caller's active role.
type WorkspaceMembership struct {
	Workspace Workspace
	Role      Role
}

// OwnershipTransfer summarizes a completed workspace ownership transfer.
type OwnershipTransfer struct {
	TenantID          TenantID
	NewOwnerID        UserID
	PreviousOwnerID   UserID
	PreviousOwnerRole Role
}

// ParseTenantID trims and validates an opaque nonblank workspace identifier.
func ParseTenantID(raw string) (TenantID, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", ErrInvalidWorkspaceID
	}
	return TenantID(trimmed), nil
}

// ParseUserID trims and validates an opaque nonblank user identifier.
func ParseUserID(raw string) (UserID, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", ErrInvalidUserID
	}
	return UserID(trimmed), nil
}

// ValidateWorkspaceName trims and checks a workspace name (1..100 Unicode characters).
func ValidateWorkspaceName(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	count := utf8.RuneCountInString(trimmed)
	if count < 1 || count > MaxWorkspaceNameRunes {
		return "", ErrInvalidWorkspaceName
	}
	return trimmed, nil
}

// NewWorkspace constructs a validated active workspace.
func NewWorkspace(id TenantID, rawName string, createdAt time.Time) (Workspace, error) {
	parsedID, err := ParseTenantID(string(id))
	if err != nil {
		return Workspace{}, err
	}
	name, err := ValidateWorkspaceName(rawName)
	if err != nil {
		return Workspace{}, err
	}
	return Workspace{
		ID:        parsedID,
		Name:      name,
		Status:    StatusActive,
		CreatedAt: createdAt.UTC(),
	}, nil
}

// ParseAssignableRole validates ordinary role inputs (admin or member only).
func ParseAssignableRole(raw string) (Role, error) {
	switch Role(strings.TrimSpace(raw)) {
	case RoleAdmin:
		return RoleAdmin, nil
	case RoleMember:
		return RoleMember, nil
	default:
		return "", ErrInvalidRole
	}
}

// IsValidPermission reports whether perm is one of the defined workspace permissions.
func IsValidPermission(perm Permission) bool {
	switch perm {
	case PermissionMembersRead,
		PermissionMembersAdd,
		PermissionMembersChangeRole,
		PermissionMembersRemove,
		PermissionOwnershipTransfer,
		PermissionResourcesRead,
		PermissionResourcesWrite:
		return true
	default:
		return false
	}
}

// HasPermission reports whether an active member with role holds perm.
func HasPermission(role Role, perm Permission) bool {
	if !IsValidPermission(perm) {
		return false
	}
	switch role {
	case RoleOwner:
		return true
	case RoleAdmin:
		switch perm {
		case PermissionMembersRead,
			PermissionMembersAdd,
			PermissionMembersRemove,
			PermissionResourcesRead,
			PermissionResourcesWrite:
			return true
		default:
			return false
		}
	case RoleMember:
		switch perm {
		case PermissionMembersRead,
			PermissionResourcesRead,
			PermissionResourcesWrite:
			return true
		default:
			return false
		}
	default:
		return false
	}
}

// ValidateAddMember enforces role-assignment rules when adding or reactivating a member.
func ValidateAddMember(callerRole, targetRole Role) error {
	if targetRole != RoleAdmin && targetRole != RoleMember {
		return ErrInvalidRole
	}
	switch callerRole {
	case RoleOwner:
		return nil
	case RoleAdmin:
		if targetRole == RoleMember {
			return nil
		}
		return ErrPermissionDenied
	default:
		return ErrPermissionDenied
	}
}

// ValidateRoleChange enforces rules for changing an existing member's role.
func ValidateRoleChange(callerRole Role, target Membership, exists bool, newRole Role) error {
	if callerRole != RoleOwner {
		return ErrPermissionDenied
	}
	if newRole != RoleAdmin && newRole != RoleMember {
		return ErrInvalidRole
	}
	if !exists || target.Status != StatusActive {
		return ErrMemberNotFound
	}
	if target.Role == RoleOwner {
		return ErrOwnerRoleConflict
	}
	return nil
}

// ValidateRemoval enforces rules for deactivating a workspace membership.
func ValidateRemoval(callerRole Role, target Membership, exists bool) error {
	if callerRole != RoleOwner && callerRole != RoleAdmin {
		return ErrPermissionDenied
	}
	if !exists || target.Status != StatusActive {
		return ErrMemberNotFound
	}
	if callerRole == RoleOwner {
		if target.Role == RoleOwner {
			return ErrOwnerRoleConflict
		}
		return nil
	}
	// Admin may remove ordinary members only.
	if target.Role != RoleMember {
		return ErrPermissionDenied
	}
	return nil
}

// ValidateOwnershipTransfer enforces rules for transferring workspace ownership.
func ValidateOwnershipTransfer(callerID UserID, callerRole Role, targetUserID UserID, target Membership, exists bool) error {
	if callerRole != RoleOwner {
		return ErrPermissionDenied
	}
	if callerID == targetUserID {
		return ErrSelfTransferConflict
	}
	if !exists || target.Status != StatusActive {
		return ErrMemberNotFound
	}
	return nil
}
