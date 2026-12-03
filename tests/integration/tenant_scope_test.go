//go:build integration

package integration_test

import (
	"context"
	"errors"
	"testing"
	"time"

	readingpg "golang-hexagonal-base/internal/modules/reading_list/adapters/postgres"
	readingdomain "golang-hexagonal-base/internal/modules/reading_list/domain"
	tenant "golang-hexagonal-base/internal/modules/tenant/domain"
	"golang-hexagonal-base/internal/platform/database/store"
	"golang-hexagonal-base/internal/shared/serviceopt"

	"gorm.io/gorm"
)

// BindTenant adapts to the transaction the service opened: it must not open one
// itself and must fail closed in every scope that is not a live, matching one.
func TestBindTenantFailsClosedOutsideAMatchingLiveTransaction(t *testing.T) {
	fx := newTenantResourceFixture(t)
	ctx := t.Context()
	accessA := tenant.Access{TenantID: fx.wsA, ActorID: "u-owner"}
	accessB := tenant.Access{TenantID: fx.wsB, ActorID: "u-other"}

	// Outside a transaction: no scope can be bound.
	if _, err := serviceopt.BindTenant(ctx, fx.scoped, accessA); !errors.Is(err, serviceopt.ErrMissingTenantScope) {
		t.Fatalf("BindTenant outside a transaction = %v, want ErrMissingTenantScope", err)
	}

	var escaped context.Context
	if err := fx.scoped.UnitOfWork(ctx, func(txCtx context.Context) error {
		scoped, err := serviceopt.BindTenant(txCtx, fx.scoped, accessA)
		if err != nil {
			return err
		}
		escaped = scoped
		// Binding the same tenant again is idempotent; another tenant is refused.
		if _, err := serviceopt.BindTenant(scoped, fx.scoped, accessA); err != nil {
			t.Errorf("rebinding the same tenant = %v", err)
		}
		if _, err := serviceopt.BindTenant(scoped, fx.scoped, accessB); !errors.Is(err, serviceopt.ErrMismatchedTenantScope) {
			t.Errorf("rebinding another tenant = %v, want ErrMismatchedTenantScope", err)
		}
		// The unbound transaction context must not satisfy a repository.
		repo := readingpg.NewRepository(fx.scoped)
		if _, err := repo.GetReadingListItemByID(txCtx, fx.wsA, "x"); !errors.Is(err, serviceopt.ErrMissingTenantScope) {
			t.Errorf("repository on an unbound transaction = %v, want ErrMissingTenantScope", err)
		}
		// A repository over a different unit of work is a foreign handle.
		foreign := readingpg.NewRepository(store.NewUnitOfWork(fx.scoped.DB().Session(&gorm.Session{NewDB: true})))
		if _, err := foreign.GetReadingListItemByID(scoped, fx.wsA, "x"); !errors.Is(err, store.ErrWrongDatabase) {
			t.Errorf("foreign repository = %v, want ErrWrongDatabase", err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	// A scoped context that outlived its transaction is rejected.
	repo := readingpg.NewRepository(fx.scoped)
	if _, err := repo.GetReadingListItemByID(escaped, fx.wsA, "x"); !errors.Is(err, store.ErrTransactionClosed) {
		t.Fatalf("escaped scope = %v, want ErrTransactionClosed", err)
	}

	// Repository writes outside any transaction never reach the database.
	item, err := readingdomain.NewItem("i1", "T", "https://example.com", false, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if err := repo.CreateReadingListItem(ctx, fx.wsA, item); !errors.Is(err, serviceopt.ErrMissingTenantScope) {
		t.Fatalf("unscoped create = %v, want ErrMissingTenantScope", err)
	}

	// A canceled context never binds.
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := serviceopt.BindTenant(canceled, fx.scoped, accessA); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled bind = %v, want context.Canceled", err)
	}
}
