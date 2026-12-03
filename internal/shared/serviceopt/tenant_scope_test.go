package serviceopt

import (
	"context"
	"errors"
	"testing"

	tenant "golang-hexagonal-base/internal/modules/tenant/domain"
	"golang-hexagonal-base/internal/platform/database/store"

	"gorm.io/gorm"
)

// The database-backed behavior of BindTenant, RequireTenant and the
// repositories (RLS, pooled connection reuse, closed and foreign
// transactions) is covered by the PostgreSQL integration suite.

func TestRequireTenantFailsClosedWithoutScope(t *testing.T) {
	root := &gorm.DB{}
	if err := RequireTenant(t.Context(), root, "one"); !errors.Is(err, ErrMissingTenantScope) {
		t.Fatalf("missing scope: %v", err)
	}
	for _, id := range []tenant.TenantID{"", " one", "one "} {
		if err := RequireTenant(t.Context(), root, id); !errors.Is(err, ErrInvalidTenantScope) {
			t.Errorf("RequireTenant(%q) = %v, want invalid scope", id, err)
		}
	}
	canceled, cancel := context.WithCancel(t.Context())
	cancel()
	if err := RequireTenant(canceled, root, "one"); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled context: %v", err)
	}
}

func TestBindTenantRejectsInvalidScopeBeforeTouchingTheDatabase(t *testing.T) {
	uow := store.NewUnitOfWork(&gorm.DB{})
	for _, access := range []tenant.Access{{}, {TenantID: "one", ActorID: " "}, {TenantID: " one", ActorID: "actor"}, {TenantID: "one"}} {
		if _, err := BindTenant(t.Context(), uow, access); !errors.Is(err, ErrInvalidTenantScope) {
			t.Errorf("BindTenant(%+v) = %v, want invalid scope", access, err)
		}
	}
	if _, err := BindTenant(t.Context(), nil, tenant.Access{TenantID: "one", ActorID: "actor"}); err == nil {
		t.Error("BindTenant accepted a nil unit of work")
	}
	canceled, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := BindTenant(canceled, uow, tenant.Access{TenantID: "one", ActorID: "actor"}); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled context: %v", err)
	}
}
