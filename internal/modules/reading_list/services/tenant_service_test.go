package services_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"golang-hexagonal-base/internal/modules/reading_list/domain"
	"golang-hexagonal-base/internal/modules/reading_list/ports"
	"golang-hexagonal-base/internal/modules/reading_list/services"
	tenant "golang-hexagonal-base/internal/modules/tenant/domain"
	"golang-hexagonal-base/internal/shared/serviceopt"
)

type txMarker struct{}

// fakeAuth returns a fixed access or error.
type fakeAuth struct {
	access ports.Access
	err    error
	calls  int
}

func (f *fakeAuth) Require(context.Context, ports.UserID, ports.TenantID, ports.Permission) (ports.Access, error) {
	f.calls++
	return f.access, f.err
}

// fakeUoW marks the callback context so repositories can prove they joined it.
type fakeUoW struct {
	calls  int
	access ports.Access
}

func (f *fakeUoW) WithinTenant(ctx context.Context, access ports.Access, fn func(context.Context) error) error {
	f.calls++
	f.access = access
	return fn(context.WithValue(ctx, txMarker{}, true))
}

// fakeRepo records whether each call received the transaction context.
type fakeRepo struct {
	item     domain.Item
	err      error
	inTx     []bool
	tenantID []ports.TenantID
}

func (f *fakeRepo) record(ctx context.Context, tenantID ports.TenantID) {
	f.inTx = append(f.inTx, ctx.Value(txMarker{}) == true)
	f.tenantID = append(f.tenantID, tenantID)
}

func (f *fakeRepo) Create(ctx context.Context, tenantID ports.TenantID, _ domain.Item) error {
	f.record(ctx, tenantID)
	return f.err
}

func (f *fakeRepo) GetByID(ctx context.Context, tenantID ports.TenantID, _ string) (domain.Item, error) {
	f.record(ctx, tenantID)
	return f.item, f.err
}

func (f *fakeRepo) List(ctx context.Context, tenantID ports.TenantID, _, _ int) ([]domain.Item, error) {
	f.record(ctx, tenantID)
	return []domain.Item{f.item}, f.err
}

func (f *fakeRepo) Count(ctx context.Context, tenantID ports.TenantID) (int, error) {
	f.record(ctx, tenantID)
	return 1, f.err
}

func (f *fakeRepo) Update(ctx context.Context, tenantID ports.TenantID, _ domain.Item) error {
	f.record(ctx, tenantID)
	return f.err
}

func (f *fakeRepo) Delete(ctx context.Context, tenantID ports.TenantID, _ string) error {
	f.record(ctx, tenantID)
	return f.err
}

func newFixture(t *testing.T) (ports.TenantItemService, *fakeAuth, *fakeUoW, *fakeRepo) {
	t.Helper()
	item, err := domain.NewItem("item-1", "Go Blog", "https://go.dev/blog", false, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	auth := &fakeAuth{access: ports.Access{TenantID: "t-1", ActorID: "u-1"}}
	uow := &fakeUoW{}
	repo := &fakeRepo{item: item}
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
	input := ports.ItemInput{Title: "Go Blog", URL: "https://go.dev/blog"}

	tests := []struct {
		name      string
		run       func(ports.TenantItemService) error
		wantCalls int
	}{
		{"create", func(s ports.TenantItemService) error {
			_, err := s.Create(ctx, "u-1", "t-1", input).Get()
			return err
		}, 1},
		{"get", func(s ports.TenantItemService) error {
			_, err := s.GetByID(ctx, "u-1", "t-1", "item-1").Get()
			return err
		}, 1},
		{"list", func(s ports.TenantItemService) error {
			_, err := s.List(ctx, "u-1", "t-1", 1, 10).Get()
			return err
		}, 2},
		{"update", func(s ports.TenantItemService) error {
			_, err := s.Update(ctx, "u-1", "t-1", "item-1", input).Get()
			return err
		}, 2},
		{"delete", func(s ports.TenantItemService) error {
			_, err := s.Delete(ctx, "u-1", "t-1", "item-1").Get()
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

	_, err := svc.Delete(t.Context(), "u-1", "t-1", "item-1").Get()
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

	got, err := svc.Create(t.Context(), "u-1", "t-1", ports.ItemInput{Title: "Go Blog", URL: "https://go.dev/blog"}).Get()
	if !errors.Is(err, boom) {
		t.Fatalf("Create error = %v, want %v", err, boom)
	}
	if got != (domain.Item{}) {
		t.Fatalf("Create value = %+v, want zero value", got)
	}
}

func TestTenantServiceUsesInjectedClockAndIDGenerator(t *testing.T) {
	fixed := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	auth := &fakeAuth{access: ports.Access{TenantID: "t-1", ActorID: "u-1"}}
	svc := services.NewTenantService(auth, &fakeUoW{}, &fakeRepo{},
		serviceopt.WithClock(func() time.Time { return fixed }),
		serviceopt.WithIDGenerator(func() string { return "item-fixed" }),
	)

	got, err := svc.Create(t.Context(), "u-1", "t-1", ports.ItemInput{Title: "Go Blog", URL: "https://go.dev/blog"}).Get()
	if err != nil {
		t.Fatal(err)
	}
	if got.ID != "item-fixed" || !got.CreatedAt.Equal(fixed) {
		t.Fatalf("Create = id %q at %v, want item-fixed at %v", got.ID, got.CreatedAt, fixed)
	}
}
