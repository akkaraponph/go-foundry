//go:build integration

package integration_test

import (
	"errors"
	"testing"
	"time"

	"go-foundry/internal/modules/core/domain"
	readingpg "go-foundry/internal/modules/reading_list/adapters/postgres"
	readingports "go-foundry/internal/modules/reading_list/ports"
	readingservices "go-foundry/internal/modules/reading_list/services"
	tenantpg "go-foundry/internal/modules/tenant/adapters/repository"
	tenant "go-foundry/internal/modules/tenant/domain"
	tenantports "go-foundry/internal/modules/tenant/ports"
	tenantservices "go-foundry/internal/modules/tenant/services"
	todopg "go-foundry/internal/modules/todo/adapters/repositories"
	todoports "go-foundry/internal/modules/todo/ports"
	todoservices "go-foundry/internal/modules/todo/services"
	"go-foundry/internal/platform/database/store"
	apperrors "go-foundry/internal/shared/errors"
)

// These tests cover, against real PostgreSQL + RLS, the tenant resource
// service behavior that fake unit-of-work unit tests used to cover:
// authorization denial happens before any work, repository errors return the
// zero value, and generated IDs and timestamps reach stored rows.

// tenantResourceFixture owns two workspaces:
//
//	wsA: u-owner (owner); u-removed was added and then removed
//	wsB: u-other (owner)
//
// u-outsider belongs to neither.
type tenantResourceFixture struct {
	auth   tenantports.WorkspaceService
	scoped *store.UnitOfWork
	wsA    tenant.TenantID
	wsB    tenant.TenantID
}

func newTenantResourceFixture(t *testing.T) tenantResourceFixture {
	t.Helper()
	env := newIsolatedDB(t, true)
	ctx := t.Context()
	seedGlobalUsers(t, env, "u-owner", "u-other", "u-outsider", "u-removed")

	controlTx := store.NewUnitOfWork(env.RuntimeDB)
	tenants := tenantservices.NewWorkspaceApplicationService(tenantpg.NewWorkspaceRepository(controlTx), controlTx)

	wsA, err := tenants.CreateWorkspace(ctx, "u-owner", "Workspace A").Get()
	if err != nil {
		t.Fatalf("create wsA: %v", err)
	}
	wsB, err := tenants.CreateWorkspace(ctx, "u-other", "Workspace B").Get()
	if err != nil {
		t.Fatalf("create wsB: %v", err)
	}
	if _, err := tenants.AddMember(ctx, "u-owner", wsA.Workspace.ID, tenantports.AddMemberInput{TargetUserID: "u-removed", Role: "member"}).Get(); err != nil {
		t.Fatalf("add u-removed: %v", err)
	}
	if _, err := tenants.RemoveMember(ctx, "u-owner", wsA.Workspace.ID, "u-removed").Get(); err != nil {
		t.Fatalf("remove u-removed: %v", err)
	}
	return tenantResourceFixture{
		auth:   tenants,
		scoped: store.NewUnitOfWork(env.RuntimeDB),
		wsA:    wsA.Workspace.ID,
		wsB:    wsB.Workspace.ID,
	}
}

func recentTimestamp(t *testing.T, got, before, after time.Time) {
	t.Helper()
	if got.Before(before) || got.After(after) {
		t.Fatalf("timestamp %v outside create window %v..%v", got, before, after)
	}
}

func persistedTimestamp(t *testing.T, got, created time.Time) {
	t.Helper()
	if delta := got.Sub(created); delta < -time.Microsecond || delta > time.Microsecond {
		t.Fatalf("persisted timestamp %v differs from created timestamp %v", got, created)
	}
}

func errorKind(err error) (apperrors.Kind, bool) {
	var appErr *apperrors.Error
	if !errors.As(err, &appErr) {
		return 0, false
	}
	return appErr.Kind, true
}

func requireKind(t *testing.T, what string, err error, want apperrors.Kind) {
	t.Helper()
	if kind, ok := errorKind(err); !ok || kind != want {
		t.Fatalf("%s error = %v (kind %v), want kind %v", what, err, kind, want)
	}
}

// deniedActors are rejected by Authorizer.Require before the service builds a
// record or opens a tenant transaction. Non-members get a concealing
// not-found, never a hint that the workspace exists.
var deniedActors = []struct {
	actor tenant.UserID
	want  error
}{
	{"u-outsider", tenant.ErrWorkspaceNotFound},
	{"u-removed", tenant.ErrWorkspaceNotFound},
	{"", tenant.ErrUnauthenticated},
}

func TestV5_TenantTodoServiceAuthorizationErrorsAndPersistence(t *testing.T) {
	fx := newTenantResourceFixture(t)
	ctx := t.Context()
	svc := todoservices.NewTodoService(fx.auth, fx.scoped, todopg.NewTodoRepository(fx.scoped))

	before := time.Now()
	created, err := svc.Create(ctx, "u-owner", fx.wsA, todoports.TodoInput{Title: "Write tests"}).Get()
	after := time.Now()
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if created.ID == "" {
		t.Fatalf("created = %+v, want non-empty ID", created)
	}
	recentTimestamp(t, created.CreatedAt, before, after)
	stored, err := svc.GetByID(ctx, "u-owner", fx.wsA, created.ID).Get()
	if err != nil {
		t.Fatalf("GetByID: %v", err)
	}
	if stored.ID != created.ID || stored.Title != "Write tests" {
		t.Fatalf("stored = %+v, want created ID and title", stored)
	}
	persistedTimestamp(t, stored.CreatedAt, created.CreatedAt)

	// Denied actors: matching error, zero value, and nothing written.
	for _, d := range deniedActors {
		got, err := svc.Create(ctx, d.actor, fx.wsA, todoports.TodoInput{Title: "Denied"}).Get()
		if !errors.Is(err, d.want) || got != (domain.Todo{}) {
			t.Fatalf("Create as %q = (%+v, %v), want zero and %v", d.actor, got, err, d.want)
		}
		if got, err := svc.GetByID(ctx, d.actor, fx.wsA, created.ID).Get(); !errors.Is(err, d.want) || got != (domain.Todo{}) {
			t.Fatalf("GetByID as %q = (%+v, %v), want zero and %v", d.actor, got, err, d.want)
		}
		if _, err := svc.Update(ctx, d.actor, fx.wsA, created.ID, todoports.TodoInput{Title: "Denied"}).Get(); !errors.Is(err, d.want) {
			t.Fatalf("Update as %q = %v, want %v", d.actor, err, d.want)
		}
		if _, err := svc.Delete(ctx, d.actor, fx.wsA, created.ID).Get(); !errors.Is(err, d.want) {
			t.Fatalf("Delete as %q = %v, want %v", d.actor, err, d.want)
		}
	}

	// A member of another workspace cannot reach wsA's row through wsB.
	if got, err := svc.GetByID(ctx, "u-other", fx.wsB, created.ID).Get(); err == nil || got != (domain.Todo{}) {
		t.Fatalf("cross-tenant GetByID = (%+v, %v), want zero and not found", got, err)
	} else {
		requireKind(t, "cross-tenant GetByID", err, apperrors.KindNotFound)
	}

	// Repository errors map to safe kinds and return the zero value.
	if got, err := svc.GetByID(ctx, "u-owner", fx.wsA, "missing").Get(); got != (domain.Todo{}) {
		t.Fatalf("GetByID missing returned %+v", got)
	} else {
		requireKind(t, "GetByID missing", err, apperrors.KindNotFound)
	}
	if got, err := svc.Update(ctx, "u-owner", fx.wsA, "missing", todoports.TodoInput{Title: "x"}).Get(); got != (domain.Todo{}) {
		t.Fatalf("Update missing returned %+v", got)
	} else {
		requireKind(t, "Update missing", err, apperrors.KindNotFound)
	}
	_, err = svc.Delete(ctx, "u-owner", fx.wsA, "missing").Get()
	requireKind(t, "Delete missing", err, apperrors.KindNotFound)

	// An invalid update fails inside the transaction and leaves the row unchanged.
	if got, err := svc.Update(ctx, "u-owner", fx.wsA, created.ID, todoports.TodoInput{Title: " "}).Get(); got != (domain.Todo{}) {
		t.Fatalf("invalid Update returned %+v", got)
	} else {
		requireKind(t, "invalid Update", err, apperrors.KindInvalid)
	}

	pageA, err := svc.List(ctx, "u-owner", fx.wsA, 1, 10).Get()
	if err != nil {
		t.Fatalf("List wsA: %v", err)
	}
	if pageA.Count != 1 || len(pageA.Items) != 1 || pageA.Items[0].Title != "Write tests" {
		t.Fatalf("wsA page = %+v, want only the original todo", pageA)
	}
	pageB, err := svc.List(ctx, "u-other", fx.wsB, 1, 10).Get()
	if err != nil {
		t.Fatalf("List wsB: %v", err)
	}
	if pageB.Count != 0 || len(pageB.Items) != 0 {
		t.Fatalf("wsB page = %+v, want empty", pageB)
	}
}

func TestV5_TenantReadingListServiceAuthorizationErrorsAndPersistence(t *testing.T) {
	fx := newTenantResourceFixture(t)
	ctx := t.Context()
	svc := readingservices.NewReadingListService(fx.auth, fx.scoped, readingpg.NewReadingListRepository(fx.scoped))
	input := readingports.ItemInput{Title: "Go Blog", URL: "https://go.dev/blog"}

	before := time.Now()
	created, err := svc.Create(ctx, "u-owner", fx.wsA, input).Get()
	after := time.Now()
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if created.ID == "" {
		t.Fatalf("created = %+v, want non-empty ID", created)
	}
	recentTimestamp(t, created.CreatedAt, before, after)
	stored, err := svc.GetByID(ctx, "u-owner", fx.wsA, created.ID).Get()
	if err != nil {
		t.Fatalf("GetByID: %v", err)
	}
	if stored.ID != created.ID || stored.URL != input.URL {
		t.Fatalf("stored = %+v, want created ID and URL", stored)
	}
	persistedTimestamp(t, stored.CreatedAt, created.CreatedAt)

	for _, d := range deniedActors {
		got, err := svc.Create(ctx, d.actor, fx.wsA, input).Get()
		if !errors.Is(err, d.want) || got.ID != "" {
			t.Fatalf("Create as %q = (%+v, %v), want zero and %v", d.actor, got, err, d.want)
		}
		if got, err := svc.GetByID(ctx, d.actor, fx.wsA, created.ID).Get(); !errors.Is(err, d.want) || got.ID != "" {
			t.Fatalf("GetByID as %q = (%+v, %v), want zero and %v", d.actor, got, err, d.want)
		}
		if _, err := svc.Update(ctx, d.actor, fx.wsA, created.ID, input).Get(); !errors.Is(err, d.want) {
			t.Fatalf("Update as %q = %v, want %v", d.actor, err, d.want)
		}
		if _, err := svc.Delete(ctx, d.actor, fx.wsA, created.ID).Get(); !errors.Is(err, d.want) {
			t.Fatalf("Delete as %q = %v, want %v", d.actor, err, d.want)
		}
	}

	if got, err := svc.GetByID(ctx, "u-other", fx.wsB, created.ID).Get(); err == nil || got.ID != "" {
		t.Fatalf("cross-tenant GetByID = (%+v, %v), want zero and not found", got, err)
	} else {
		requireKind(t, "cross-tenant GetByID", err, apperrors.KindNotFound)
	}

	if got, err := svc.GetByID(ctx, "u-owner", fx.wsA, "missing").Get(); got.ID != "" {
		t.Fatalf("GetByID missing returned %+v", got)
	} else {
		requireKind(t, "GetByID missing", err, apperrors.KindNotFound)
	}
	if got, err := svc.Update(ctx, "u-owner", fx.wsA, "missing", input).Get(); got.ID != "" {
		t.Fatalf("Update missing returned %+v", got)
	} else {
		requireKind(t, "Update missing", err, apperrors.KindNotFound)
	}
	_, err = svc.Delete(ctx, "u-owner", fx.wsA, "missing").Get()
	requireKind(t, "Delete missing", err, apperrors.KindNotFound)

	if got, err := svc.Update(ctx, "u-owner", fx.wsA, created.ID, readingports.ItemInput{Title: " ", URL: input.URL}).Get(); got.ID != "" {
		t.Fatalf("invalid Update returned %+v", got)
	} else {
		requireKind(t, "invalid Update", err, apperrors.KindInvalid)
	}

	pageA, err := svc.List(ctx, "u-owner", fx.wsA, 1, 10).Get()
	if err != nil {
		t.Fatalf("List wsA: %v", err)
	}
	if pageA.Count != 1 || len(pageA.Items) != 1 || pageA.Items[0].Title != input.Title {
		t.Fatalf("wsA page = %+v, want only the original item", pageA)
	}
	pageB, err := svc.List(ctx, "u-other", fx.wsB, 1, 10).Get()
	if err != nil {
		t.Fatalf("List wsB: %v", err)
	}
	if pageB.Count != 0 || len(pageB.Items) != 0 {
		t.Fatalf("wsB page = %+v, want empty", pageB)
	}
}
