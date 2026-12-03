package domain

import (
	"strings"
	"testing"
	"time"

	apperrors "golang-hexagonal-base/internal/shared/errors"
)

func TestWorkspaceValidation(t *testing.T) {
	now := time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)
	tests := []struct {
		name    string
		id      TenantID
		wsName  string
		wantErr error
	}{
		{"valid ascii", "ws-1", "  Engineering  ", nil},
		{"valid 100 unicode runes", "ws-2", strings.Repeat("ก", 100), nil},
		{"blank id", "   ", "Engineering", ErrInvalidWorkspaceID},
		{"blank name", "ws-1", "   ", ErrInvalidWorkspaceName},
		{"101 unicode runes", "ws-1", strings.Repeat("ก", 101), ErrInvalidWorkspaceName},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ws, err := NewWorkspace(tt.id, tt.wsName, now)
			if tt.wantErr != nil {
				if !apperrors.Is(err, tt.wantErr) {
					t.Fatalf("NewWorkspace error = %v, want %v", err, tt.wantErr)
				}
				return
			}
			if err != nil || ws.Status != StatusActive || ws.Name != strings.TrimSpace(tt.wsName) {
				t.Fatalf("NewWorkspace = (%+v, %v)", ws, err)
			}
		})
	}
}

func TestHasPermissionMatrix(t *testing.T) {
	allPerms := []Permission{
		PermissionMembersRead,
		PermissionMembersAdd,
		PermissionMembersChangeRole,
		PermissionMembersRemove,
		PermissionOwnershipTransfer,
		PermissionResourcesRead,
		PermissionResourcesWrite,
	}
	want := map[Role]map[Permission]bool{
		RoleOwner: {
			PermissionMembersRead:       true,
			PermissionMembersAdd:        true,
			PermissionMembersChangeRole: true,
			PermissionMembersRemove:     true,
			PermissionOwnershipTransfer: true,
			PermissionResourcesRead:     true,
			PermissionResourcesWrite:    true,
		},
		RoleAdmin: {
			PermissionMembersRead:       true,
			PermissionMembersAdd:        true,
			PermissionMembersChangeRole: false,
			PermissionMembersRemove:     true,
			PermissionOwnershipTransfer: false,
			PermissionResourcesRead:     true,
			PermissionResourcesWrite:    true,
		},
		RoleMember: {
			PermissionMembersRead:       true,
			PermissionMembersAdd:        false,
			PermissionMembersChangeRole: false,
			PermissionMembersRemove:     false,
			PermissionOwnershipTransfer: false,
			PermissionResourcesRead:     true,
			PermissionResourcesWrite:    true,
		},
	}
	for role, perms := range want {
		for _, perm := range allPerms {
			if got := HasPermission(role, perm); got != perms[perm] {
				t.Errorf("HasPermission(%q, %q) = %v, want %v", role, perm, got, perms[perm])
			}
		}
	}
	if HasPermission(RoleOwner, Permission("workspace.unknown")) {
		t.Fatal("HasPermission accepted unknown permission")
	}
}

func TestMembershipTransitionRules(t *testing.T) {
	if _, err := ParseAssignableRole("owner"); !apperrors.Is(err, ErrInvalidRole) {
		t.Fatalf("ParseAssignableRole(owner) = %v, want ErrInvalidRole", err)
	}
	if err := ValidateAddMember(RoleAdmin, RoleAdmin); !apperrors.Is(err, ErrPermissionDenied) {
		t.Fatalf("ValidateAddMember(admin, admin) = %v, want ErrPermissionDenied", err)
	}
	if err := ValidateAddMember(RoleAdmin, RoleMember); err != nil {
		t.Fatalf("ValidateAddMember(admin, member) = %v, want nil", err)
	}
	if err := ValidateAddMember(RoleOwner, RoleAdmin); err != nil {
		t.Fatalf("ValidateAddMember(owner, admin) = %v, want nil", err)
	}

	activeOwner := Membership{TenantID: "t1", UserID: "u1", Role: RoleOwner, Status: StatusActive}
	activeAdmin := Membership{TenantID: "t1", UserID: "u2", Role: RoleAdmin, Status: StatusActive}
	activeMember := Membership{TenantID: "t1", UserID: "u3", Role: RoleMember, Status: StatusActive}
	inactiveMember := Membership{TenantID: "t1", UserID: "u4", Role: RoleMember, Status: StatusInactive}

	if err := ValidateRoleChange(RoleAdmin, activeMember, true, RoleAdmin); !apperrors.Is(err, ErrPermissionDenied) {
		t.Fatalf("admin role change = %v, want ErrPermissionDenied", err)
	}
	if err := ValidateRoleChange(RoleOwner, activeOwner, true, RoleAdmin); !apperrors.Is(err, ErrOwnerRoleConflict) {
		t.Fatalf("owner demote self = %v, want ErrOwnerRoleConflict", err)
	}
	if err := ValidateRoleChange(RoleOwner, inactiveMember, true, RoleAdmin); !apperrors.Is(err, ErrMemberNotFound) {
		t.Fatalf("inactive role change = %v, want ErrMemberNotFound", err)
	}
	if err := ValidateRoleChange(RoleOwner, activeMember, true, RoleAdmin); err != nil {
		t.Fatalf("owner promote member = %v, want nil", err)
	}

	if err := ValidateRemoval(RoleOwner, activeOwner, true); !apperrors.Is(err, ErrOwnerRoleConflict) {
		t.Fatalf("owner remove self = %v, want ErrOwnerRoleConflict", err)
	}
	if err := ValidateRemoval(RoleAdmin, activeAdmin, true); !apperrors.Is(err, ErrPermissionDenied) {
		t.Fatalf("admin remove admin = %v, want ErrPermissionDenied", err)
	}
	if err := ValidateRemoval(RoleAdmin, activeMember, true); err != nil {
		t.Fatalf("admin remove member = %v, want nil", err)
	}
	if err := ValidateRemoval(RoleOwner, inactiveMember, true); !apperrors.Is(err, ErrMemberNotFound) {
		t.Fatalf("remove inactive = %v, want ErrMemberNotFound", err)
	}

	if err := ValidateOwnershipTransfer("u1", RoleOwner, "u1", activeOwner, true); !apperrors.Is(err, ErrSelfTransferConflict) {
		t.Fatalf("self transfer = %v, want ErrSelfTransferConflict", err)
	}
	if err := ValidateOwnershipTransfer("u1", RoleOwner, "u4", inactiveMember, true); !apperrors.Is(err, ErrMemberNotFound) {
		t.Fatalf("transfer to inactive = %v, want ErrMemberNotFound", err)
	}
	if err := ValidateOwnershipTransfer("u1", RoleOwner, "u3", activeMember, true); err != nil {
		t.Fatalf("transfer to active member = %v, want nil", err)
	}
}
