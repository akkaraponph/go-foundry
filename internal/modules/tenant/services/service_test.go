package services_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"

	domain "golang-hexagonal-base/internal/modules/tenant/domain"
	"golang-hexagonal-base/internal/modules/tenant/ports"
	"golang-hexagonal-base/internal/modules/tenant/services"
	apperrors "golang-hexagonal-base/internal/shared/errors"
	"golang-hexagonal-base/internal/shared/helpers"
)

type fakeRepo struct {
	users       map[domain.UserID]bool
	workspaces  map[domain.TenantID]domain.Workspace
	memberships map[domain.TenantID]map[domain.UserID]domain.Membership
	failCreate  bool
}

func newFakeRepo() *fakeRepo {
	return &fakeRepo{
		users:       map[domain.UserID]bool{},
		workspaces:  map[domain.TenantID]domain.Workspace{},
		memberships: map[domain.TenantID]map[domain.UserID]domain.Membership{},
	}
}

type fakeUnitOfWork struct {
	snapshot func() func()
}

func (f fakeUnitOfWork) WithinTx(ctx context.Context, fn func(context.Context) error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	restore := f.snapshot()
	if err := fn(ctx); err != nil {
		restore()
		return err
	}
	return ctx.Err()
}

func (r *fakeRepo) makeSnapshot() func() {
	wsCopy := make(map[domain.TenantID]domain.Workspace, len(r.workspaces))
	for k, v := range r.workspaces {
		wsCopy[k] = v
	}
	memCopy := make(map[domain.TenantID]map[domain.UserID]domain.Membership, len(r.memberships))
	for t, m := range r.memberships {
		inner := make(map[domain.UserID]domain.Membership, len(m))
		for u, mv := range m {
			inner[u] = mv
		}
		memCopy[t] = inner
	}
	return func() {
		r.workspaces = wsCopy
		r.memberships = memCopy
	}
}

func (r *fakeRepo) UserExists(_ context.Context, userID domain.UserID) (bool, error) {
	return r.users[userID], nil
}

func (r *fakeRepo) CreateWorkspace(_ context.Context, ws domain.Workspace, owner domain.Membership) error {
	r.workspaces[ws.ID] = ws
	if r.failCreate {
		return errors.New("simulated membership insert failure")
	}
	if r.memberships[ws.ID] == nil {
		r.memberships[ws.ID] = map[domain.UserID]domain.Membership{}
	}
	r.memberships[ws.ID][owner.UserID] = owner
	return nil
}

func (r *fakeRepo) GetWorkspace(_ context.Context, tenantID domain.TenantID) (domain.Workspace, bool, error) {
	ws, ok := r.workspaces[tenantID]
	return ws, ok, nil
}

func (r *fakeRepo) LockWorkspace(ctx context.Context, tenantID domain.TenantID) (domain.Workspace, bool, error) {
	return r.GetWorkspace(ctx, tenantID)
}

func (r *fakeRepo) GetMembership(_ context.Context, tenantID domain.TenantID, userID domain.UserID) (domain.Membership, bool, error) {
	m, ok := r.memberships[tenantID][userID]
	return m, ok, nil
}

func (r *fakeRepo) SaveMembership(_ context.Context, membership domain.Membership) error {
	if r.memberships[membership.TenantID] == nil {
		r.memberships[membership.TenantID] = map[domain.UserID]domain.Membership{}
	}
	r.memberships[membership.TenantID][membership.UserID] = membership
	return nil
}

func (r *fakeRepo) UpdateMembershipRole(_ context.Context, tenantID domain.TenantID, userID domain.UserID, role domain.Role) (domain.Membership, error) {
	m, ok := r.memberships[tenantID][userID]
	if !ok || m.Status != domain.StatusActive {
		return domain.Membership{}, domain.ErrMemberNotFound
	}
	m.Role = role
	r.memberships[tenantID][userID] = m
	return m, nil
}

func (r *fakeRepo) DeactivateMembership(_ context.Context, tenantID domain.TenantID, userID domain.UserID) error {
	m, ok := r.memberships[tenantID][userID]
	if !ok || m.Status != domain.StatusActive {
		return domain.ErrMemberNotFound
	}
	m.Status = domain.StatusInactive
	r.memberships[tenantID][userID] = m
	return nil
}

func (r *fakeRepo) SwapOwnership(_ context.Context, tenantID domain.TenantID, previousOwnerID, newOwnerID domain.UserID) error {
	prev := r.memberships[tenantID][previousOwnerID]
	next := r.memberships[tenantID][newOwnerID]
	prev.Role = domain.RoleAdmin
	next.Role = domain.RoleOwner
	r.memberships[tenantID][previousOwnerID] = prev
	r.memberships[tenantID][newOwnerID] = next
	return nil
}

func (r *fakeRepo) ListCallerWorkspaces(_ context.Context, userID domain.UserID, _, _ int) ([]domain.WorkspaceMembership, error) {
	var out []domain.WorkspaceMembership
	for tid, ws := range r.workspaces {
		if ws.Status != domain.StatusActive {
			continue
		}
		if m, ok := r.memberships[tid][userID]; ok && m.Status == domain.StatusActive {
			out = append(out, domain.WorkspaceMembership{Workspace: ws, Role: m.Role})
		}
	}
	return out, nil
}

func (r *fakeRepo) CountCallerWorkspaces(ctx context.Context, userID domain.UserID) (int, error) {
	items, err := r.ListCallerWorkspaces(ctx, userID, 1, 100)
	return len(items), err
}

func (r *fakeRepo) ListActiveMembers(_ context.Context, tenantID domain.TenantID, _, _ int) ([]domain.Membership, error) {
	var out []domain.Membership
	for _, m := range r.memberships[tenantID] {
		if m.Status == domain.StatusActive {
			out = append(out, m)
		}
	}
	return out, nil
}

func (r *fakeRepo) CountActiveMembers(ctx context.Context, tenantID domain.TenantID) (int, error) {
	items, err := r.ListActiveMembers(ctx, tenantID, 1, 100)
	return len(items), err
}

func TestService_WorkspaceLifecycleAndAuthorization(t *testing.T) {
	repo := newFakeRepo()
	repo.users["u-owner"] = true
	repo.users["u-admin"] = true
	repo.users["u-member"] = true

	var logBuf bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&logBuf, nil))
	fixedNow := time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)
	svc := services.NewService(
		repo,
		fakeUnitOfWork{snapshot: repo.makeSnapshot},
		services.WithClock(func() time.Time { return fixedNow }),
		services.WithIDGenerator(func() string { return "ws-1" }),
		services.WithLogger(logger),
	)

	ctx := helpers.WithCorrelationID(t.Context(), "corr-test-1")

	// Failed creation rolls back and leaves zero orphan workspaces.
	repo.failCreate = true
	if _, err := svc.CreateWorkspace(ctx, "u-owner", "Acme").Get(); err == nil {
		t.Fatal("CreateWorkspace succeeded when repository failed")
	}
	if len(repo.workspaces) != 0 {
		t.Fatalf("orphan workspaces after failed creation = %d, want 0", len(repo.workspaces))
	}
	repo.failCreate = false

	// Unknown global user returns 401 and logs correlation_id without secrets.
	if _, err := svc.CreateWorkspace(ctx, "u-ghost", "Acme").Get(); !apperrors.Is(err, domain.ErrUnauthenticated) {
		t.Fatalf("unknown user error = %v, want ErrUnauthenticated", err)
	}
	if !strings.Contains(logBuf.String(), `"correlation_id":"corr-test-1"`) ||
		!strings.Contains(logBuf.String(), `"outcome":"unknown_subject"`) {
		t.Fatalf("audit log missing expected fields: %s", logBuf.String())
	}

	// Create workspace succeeds and assigns caller as owner.
	created, err := svc.CreateWorkspace(ctx, "u-owner", " Acme ").Get()
	if err != nil || created.Workspace.ID != "ws-1" || created.Role != domain.RoleOwner {
		t.Fatalf("CreateWorkspace = (%+v, %v)", created, err)
	}

	// Owner adds u-admin as admin and u-member as member.
	if _, err := svc.AddMember(ctx, "u-owner", "ws-1", ports.AddMemberInput{
		TargetUserID: "u-admin",
		Role:         "admin",
	}).Get(); err != nil {
		t.Fatalf("owner add admin: %v", err)
	}
	if _, err := svc.AddMember(ctx, "u-admin", "ws-1", ports.AddMemberInput{
		TargetUserID: "u-member",
		Role:         "member",
	}).Get(); err != nil {
		t.Fatalf("admin add member: %v", err)
	}

	// Duplicate active add maps to 409 conflict.
	if _, err := svc.AddMember(ctx, "u-owner", "ws-1", ports.AddMemberInput{
		TargetUserID: "u-member",
		Role:         "member",
	}).Get(); !apperrors.Is(err, domain.ErrMemberAlreadyExists) {
		t.Fatalf("duplicate add = %v, want ErrMemberAlreadyExists", err)
	}

	// Admin cannot add or promote to admin (403).
	repo.users["u-candidate"] = true
	if _, err := svc.AddMember(ctx, "u-admin", "ws-1", ports.AddMemberInput{
		TargetUserID: "u-candidate",
		Role:         "admin",
	}).Get(); !apperrors.Is(err, domain.ErrPermissionDenied) {
		t.Fatalf("admin add admin = %v, want ErrPermissionDenied", err)
	}
	if _, err := svc.ChangeMemberRole(ctx, "u-admin", "ws-1", "u-member", "admin").Get(); !apperrors.Is(err, domain.ErrPermissionDenied) {
		t.Fatalf("admin change role = %v, want ErrPermissionDenied", err)
	}

	// Unknown target user returns 404 after caller authorization.
	if _, err := svc.AddMember(ctx, "u-owner", "ws-1", ports.AddMemberInput{
		TargetUserID: "u-missing",
		Role:         "member",
	}).Get(); !apperrors.Is(err, domain.ErrUserNotFound) {
		t.Fatalf("add missing user = %v, want ErrUserNotFound", err)
	}

	// Admin removes member, removed member immediately gets 404 on Require, and can be reactivated.
	if _, err := svc.RemoveMember(ctx, "u-admin", "ws-1", "u-member").Get(); err != nil {
		t.Fatalf("admin remove member: %v", err)
	}
	if _, err := svc.Require(ctx, "u-member", "ws-1", domain.PermissionResourcesRead); !apperrors.Is(err, domain.ErrWorkspaceNotFound) {
		t.Fatalf("removed member Require = %v, want ErrWorkspaceNotFound (concealed 404)", err)
	}
	reactivated, err := svc.AddMember(ctx, "u-admin", "ws-1", ports.AddMemberInput{
		TargetUserID: "u-member",
		Role:         "member",
	}).Get()
	if err != nil || reactivated.Status != domain.StatusActive || reactivated.Role != domain.RoleMember {
		t.Fatalf("reactivate member = (%+v, %v)", reactivated, err)
	}

	// Ownership transfer demotes former owner to admin and promotes target to owner.
	xfer, err := svc.TransferOwnership(ctx, "u-owner", "ws-1", "u-member").Get()
	if err != nil || xfer.NewOwnerID != "u-member" || xfer.PreviousOwnerRole != domain.RoleAdmin {
		t.Fatalf("TransferOwnership = (%+v, %v)", xfer, err)
	}

	// Canceled context returns context.Canceled without touching repository.
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := svc.Require(canceled, "u-member", "ws-1", domain.PermissionResourcesRead); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled Require = %v, want context.Canceled", err)
	}
}
