package services_test

import (
	"context"
	"errors"
	"testing"
	"time"

	coredomain "golang-hexagonal-base/internal/modules/core/domain"
	tenant "golang-hexagonal-base/internal/modules/tenant/domain"
	"golang-hexagonal-base/internal/modules/todo/ports"
	"golang-hexagonal-base/internal/modules/todo/services"
	"golang-hexagonal-base/internal/shared/serviceopt"
)

type txMarker struct{}

// fakeAuth returns a fixed access or error.
type fakeAuth struct {
	access tenant.Access
	err    error
}

func (f *fakeAuth) Require(context.Context, tenant.UserID, tenant.TenantID, tenant.Permission) (tenant.Access, error) {
	return f.access, f.err
}

// fakeUoW marks the callback context so repositories can prove they joined it.
type fakeUoW struct {
	calls  int
	access tenant.Access
}

func (f *fakeUoW) WithinTenant(ctx context.Context, access tenant.Access, fn func(context.Context) error) error {
	f.calls++
	f.access = access
	return fn(context.WithValue(ctx, txMarker{}, true))
}

// fakeRepo records whether each call received the transaction context.
type fakeRepo struct {
	todo     coredomain.Todo
	err      error
	inTx     []bool
	tenantID []tenant.TenantID
}

func (f *fakeRepo) record(ctx context.Context, tenantID tenant.TenantID) {
	f.inTx = append(f.inTx, ctx.Value(txMarker{}) == true)
	f.tenantID = append(f.tenantID, tenantID)
}

func (f *fakeRepo) Create(ctx context.Context, tenantID tenant.TenantID, _ coredomain.Todo) error {
	f.record(ctx, tenantID)
	return f.err
}

func (f *fakeRepo) GetByID(ctx context.Context, tenantID tenant.TenantID, _ string) (coredomain.Todo, error) {
	f.record(ctx, tenantID)
	return f.todo, f.err
}

func (f *fakeRepo) List(ctx context.Context, tenantID tenant.TenantID, _, _ int) ([]coredomain.Todo, error) {
	f.record(ctx, tenantID)
	return []coredomain.Todo{f.todo}, f.err
}

func (f *fakeRepo) Count(ctx context.Context, tenantID tenant.TenantID) (int, error) {
	f.record(ctx, tenantID)
	return 1, f.err
}

func (f *fakeRepo) Update(ctx context.Context, tenantID tenant.TenantID, _ coredomain.Todo) error {
	f.record(ctx, tenantID)
	return f.err
}

func (f *fakeRepo) Delete(ctx context.Context, tenantID tenant.TenantID, _ string) error {
	f.record(ctx, tenantID)
	return f.err
}

func newFixture(t *testing.T) (ports.TenantTodoService, *fakeAuth, *fakeUoW, *fakeRepo) {
	t.Helper()
	todo, err := coredomain.NewTodo("todo-1", "Plan", "", false, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	auth := &fakeAuth{access: tenant.Access{TenantID: "t-1", ActorID: "u-1"}}
	uow := &fakeUoW{}
	repo := &fakeRepo{todo: todo}
	return services.NewTenantService(auth, uow, repo), auth, uow, repo
}

func assertAllInTx(t *testing.T, repo *fakeRepo, wantCalls int) {
	t.Helper()
	if len(repo.inTx) != wantCalls {
		t.Fatalf("repository calls = %d, want %d", len(repo.inTx), wantCalls)
	}
	for i, in := range repo.inTx {
		if !in {
			t.Fatalf("repository call %d ran outside the transaction context", i)
		}
		if repo.tenantID[i] != "t-1" {
			t.Fatalf("repository call %d tenant = %q, want t-1", i, repo.tenantID[i])
		}
	}
}

func TestTenantServiceRunsRepositoryCallsInsideUnitOfWork(t *testing.T) {
	ctx := t.Context()
	input := ports.TodoInput{Title: "Plan"}

	tests := []struct {
		name      string
		run       func(ports.TenantTodoService) error
		wantCalls int
	}{
		{"create", func(s ports.TenantTodoService) error {
			_, err := s.Create(ctx, "u-1", "t-1", input).Get()
			return err
		}, 1},
		{"get", func(s ports.TenantTodoService) error {
			_, err := s.GetByID(ctx, "u-1", "t-1", "todo-1").Get()
			return err
		}, 1},
		{"list", func(s ports.TenantTodoService) error {
			_, err := s.List(ctx, "u-1", "t-1", 1, 10).Get()
			return err
		}, 2},
		{"update", func(s ports.TenantTodoService) error {
			_, err := s.Update(ctx, "u-1", "t-1", "todo-1", input).Get()
			return err
		}, 2},
		{"delete", func(s ports.TenantTodoService) error {
			_, err := s.Delete(ctx, "u-1", "t-1", "todo-1").Get()
			return err
		}, 1},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			svc, _, uow, repo := newFixture(t)
			if err := tc.run(svc); err != nil {
				t.Fatalf("%s: %v", tc.name, err)
			}
			if uow.calls != 1 {
				t.Fatalf("WithinTenant calls = %d, want 1", uow.calls)
			}
			if want := (tenant.Access{TenantID: "t-1", ActorID: "u-1"}); uow.access != want {
				t.Fatalf("WithinTenant access = %+v, want %+v", uow.access, want)
			}
			assertAllInTx(t, repo, tc.wantCalls)
		})
	}
}

func TestTenantServiceAuthorizationDenialSkipsUnitOfWork(t *testing.T) {
	svc, auth, uow, repo := newFixture(t)
	denied := errors.New("denied")
	auth.err = denied

	_, err := svc.Delete(t.Context(), "u-1", "t-1", "todo-1").Get()
	if !errors.Is(err, denied) {
		t.Fatalf("Delete error = %v, want %v", err, denied)
	}
	if uow.calls != 0 || len(repo.inTx) != 0 {
		t.Fatalf("denied request opened a transaction (%d) or touched the repository (%d)", uow.calls, len(repo.inTx))
	}
}

func TestTenantServiceRepositoryErrorReturnsZeroValue(t *testing.T) {
	svc, _, _, repo := newFixture(t)
	boom := errors.New("boom")
	repo.err = boom

	got, err := svc.Create(t.Context(), "u-1", "t-1", ports.TodoInput{Title: "Plan"}).Get()
	if !errors.Is(err, boom) {
		t.Fatalf("Create error = %v, want %v", err, boom)
	}
	if got != (coredomain.Todo{}) {
		t.Fatalf("Create value = %+v, want zero value", got)
	}
}

func TestTenantServiceUsesInjectedClockAndIDGenerator(t *testing.T) {
	fixed := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	auth := &fakeAuth{access: tenant.Access{TenantID: "t-1", ActorID: "u-1"}}
	svc := services.NewTenantService(auth, &fakeUoW{}, &fakeRepo{},
		serviceopt.WithClock(func() time.Time { return fixed }),
		serviceopt.WithIDGenerator(func() string { return "todo-fixed" }),
	)

	got, err := svc.Create(t.Context(), "u-1", "t-1", ports.TodoInput{Title: "Plan"}).Get()
	if err != nil {
		t.Fatal(err)
	}
	if got.ID != "todo-fixed" || !got.CreatedAt.Equal(fixed) {
		t.Fatalf("Create = id %q at %v, want todo-fixed at %v", got.ID, got.CreatedAt, fixed)
	}
}
