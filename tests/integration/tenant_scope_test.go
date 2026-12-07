//go:build integration

package integration_test

import (
	"context"
	"errors"
	"testing"
	"time"

	readingpg "go-foundry/internal/modules/reading_list/adapters/postgres"
	readingdomain "go-foundry/internal/modules/reading_list/domain"
	tenant "go-foundry/internal/modules/tenant/domain"
	"go-foundry/internal/platform/database/store"
	"go-foundry/internal/shared/helpers"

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
	if _, err := helpers.BindTenant(ctx, fx.scoped, accessA); !errors.Is(err, helpers.ErrMissingTenantScope) {
		t.Fatalf("BindTenant outside a transaction = %v, want ErrMissingTenantScope", err)
	}

	var escaped context.Context
	if err := fx.scoped.UnitOfWork(ctx, func(txCtx context.Context) error {
		scoped, err := helpers.BindTenant(txCtx, fx.scoped, accessA)
		if err != nil {
			return err
		}
		escaped = scoped
		// Binding the same tenant again is idempotent; another tenant is refused.
		if _, err := helpers.BindTenant(scoped, fx.scoped, accessA); err != nil {
			t.Errorf("rebinding the same tenant = %v", err)
		}
		if _, err := helpers.BindTenant(scoped, fx.scoped, accessB); !errors.Is(err, helpers.ErrMismatchedTenantScope) {
			t.Errorf("rebinding another tenant = %v, want ErrMismatchedTenantScope", err)
		}
		// The unbound transaction context must not satisfy a repository.
		repo := readingpg.NewReadingListRepository(fx.scoped)
		if _, err := repo.GetReadingListItemByID(txCtx, fx.wsA, "x"); !errors.Is(err, helpers.ErrMissingTenantScope) {
			t.Errorf("repository on an unbound transaction = %v, want ErrMissingTenantScope", err)
		}
		// A repository over a different unit of work is a foreign handle.
		foreign := readingpg.NewReadingListRepository(store.NewUnitOfWork(fx.scoped.DB().Session(&gorm.Session{NewDB: true})))
		if _, err := foreign.GetReadingListItemByID(scoped, fx.wsA, "x"); !errors.Is(err, store.ErrWrongDatabase) {
			t.Errorf("foreign repository = %v, want ErrWrongDatabase", err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	// A scoped context that outlived its transaction is rejected.
	repo := readingpg.NewReadingListRepository(fx.scoped)
	if _, err := repo.GetReadingListItemByID(escaped, fx.wsA, "x"); !errors.Is(err, store.ErrTransactionClosed) {
		t.Fatalf("escaped scope = %v, want ErrTransactionClosed", err)
	}

	// Repository writes outside any transaction never reach the database.
	item, err := readingdomain.NewItem("i1", "T", "https://example.com", false, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if err := repo.CreateReadingListItem(ctx, fx.wsA, item); !errors.Is(err, helpers.ErrMissingTenantScope) {
		t.Fatalf("unscoped create = %v, want ErrMissingTenantScope", err)
	}

	// A canceled context never binds.
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := helpers.BindTenant(canceled, fx.scoped, accessA); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled bind = %v, want context.Canceled", err)
	}
}
