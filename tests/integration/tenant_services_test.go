//go:build integration

package integration_test

import (
	"errors"
	"fmt"
	"sync/atomic"
	"testing"
	"time"

	"golang-hexagonal-base/internal/modules/core/domain"
	readingpg "golang-hexagonal-base/internal/modules/reading_list/adapters/postgres"
	readingports "golang-hexagonal-base/internal/modules/reading_list/ports"
	readingservices "golang-hexagonal-base/internal/modules/reading_list/services"
	tenantpg "golang-hexagonal-base/internal/modules/tenant/adapters/repository"
	tenant "golang-hexagonal-base/internal/modules/tenant/domain"
	tenantports "golang-hexagonal-base/internal/modules/tenant/ports"
	tenantservices "golang-hexagonal-base/internal/modules/tenant/services"
	todopg "golang-hexagonal-base/internal/modules/todo/adapters/postgres"
	todoports "golang-hexagonal-base/internal/modules/todo/ports"
	todoservices "golang-hexagonal-base/internal/modules/todo/services"
	"golang-hexagonal-base/internal/platform/database/store"
	apperrors "golang-hexagonal-base/internal/shared/errors"
	"golang-hexagonal-base/internal/shared/serviceopt"
)

// These tests cover, against real PostgreSQL + RLS, the tenant resource
// service behavior that fake unit-of-work unit tests used to cover:
// authorization denial happens before any work, repository errors return the
// zero value, and the injected clock and ID generator reach stored rows.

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
	tenants := tenantservices.NewTenantService(tenantpg.NewRepository(controlTx), controlTx)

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

// countingIDs returns sequential IDs and counts calls, so a test can prove a
// denied request stopped before building a record.
type countingIDs struct {
	prefix string
	calls  atomic.Int32
}

func (c *countingIDs) next() string { return fmt.Sprintf("%s-%d", c.prefix, c.calls.Add(1)) }

// fixedClock has sub-second precision that PostgreSQL timestamptz keeps
// (microseconds), so a round trip can be compared exactly.
var fixedClock = time.Date(2026, 12, 3, 10, 30, 0, 123456000, time.UTC)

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

func TestV5_TenantTodoServiceAuthorizationErrorsAndInjectedDeps(t *testing.T) {
	fx := newTenantResourceFixture(t)
	ctx := t.Context()
	ids := &countingIDs{prefix: "todo"}
	svc := todoservices.NewTenantService(fx.auth, fx.scoped, todopg.NewRepository(fx.scoped),
		serviceopt.WithClock(func() time.Time { return fixedClock }),
		serviceopt.WithIDGenerator(ids.next),
	)

	// Injected clock and ID generator reach the stored row.
	created, err := svc.Create(ctx, "u-owner", fx.wsA, todoports.TodoInput{Title: "Write tests"}).Get()
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if created.ID != "todo-1" || !created.CreatedAt.Equal(fixedClock) {
		t.Fatalf("created = %+v, want ID todo-1 at %v", created, fixedClock)
	}
	stored, err := svc.GetByID(ctx, "u-owner", fx.wsA, created.ID).Get()
	if err != nil {
		t.Fatalf("GetByID: %v", err)
	}
	if stored.ID != "todo-1" || !stored.CreatedAt.Equal(fixedClock) || stored.Title != "Write tests" {
		t.Fatalf("stored = %+v, want the injected ID and clock", stored)
	}

	// Denied actors: matching error, zero value, no ID generated, nothing written.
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
	if calls := ids.calls.Load(); calls != 1 {
		t.Fatalf("ID generator called %d times, want 1 (denials must stop before building a record)", calls)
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

func TestV5_TenantReadingListServiceAuthorizationErrorsAndInjectedDeps(t *testing.T) {
	fx := newTenantResourceFixture(t)
	ctx := t.Context()
	ids := &countingIDs{prefix: "item"}
	svc := readingservices.NewTenantService(fx.auth, fx.scoped, readingpg.NewRepository(fx.scoped),
		serviceopt.WithClock(func() time.Time { return fixedClock }),
		serviceopt.WithIDGenerator(ids.next),
	)
	input := readingports.ItemInput{Title: "Go Blog", URL: "https://go.dev/blog"}

	created, err := svc.Create(ctx, "u-owner", fx.wsA, input).Get()
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if created.ID != "item-1" || !created.CreatedAt.Equal(fixedClock) {
		t.Fatalf("created = %+v, want ID item-1 at %v", created, fixedClock)
	}
	stored, err := svc.GetByID(ctx, "u-owner", fx.wsA, created.ID).Get()
	if err != nil {
		t.Fatalf("GetByID: %v", err)
	}
	if stored.ID != "item-1" || !stored.CreatedAt.Equal(fixedClock) || stored.URL != input.URL {
		t.Fatalf("stored = %+v, want the injected ID and clock", stored)
	}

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
	if calls := ids.calls.Load(); calls != 1 {
		t.Fatalf("ID generator called %d times, want 1 (denials must stop before building a record)", calls)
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
