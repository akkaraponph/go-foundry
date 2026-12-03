package serviceopt

import (
	"context"
	"errors"
	"fmt"
	"strings"

	tenant "golang-hexagonal-base/internal/modules/tenant/domain"
	"golang-hexagonal-base/internal/platform/database"
	"golang-hexagonal-base/internal/platform/database/store"
	apperrors "golang-hexagonal-base/internal/shared/errors"

	"gorm.io/gorm"
)

var (
	ErrMissingTenantScope    = apperrors.Internal("database.missing_tenant_scope", "operation requires an active tenant scope")
	ErrInvalidTenantScope    = apperrors.Internal("database.invalid_tenant_scope", "invalid tenant access scope")
	ErrMismatchedTenantScope = apperrors.Internal("database.mismatched_tenant_scope", "repository tenant does not match active transaction scope")
)

type tenantScopeKey struct{}

// tenantScope records which tenant the surrounding transaction is bound to and
// which database handle opened that transaction. It is immutable: whether the
// transaction is still open is answered by store.Work, not by this value.
type tenantScope struct {
	root   *gorm.DB
	access tenant.Access
}

// BindTenant binds the authorized tenant to the PostgreSQL transaction that
// the service already opened with uow.UnitOfWork, so row-level security
// policies see it as the transaction-local setting app.tenant_id. It never
// opens a transaction of its own. Call it first inside the UnitOfWork
// callback, after the actor was authorized, and pass the returned context to
// every repository call:
//
//	err := uow.UnitOfWork(ctx, func(txCtx context.Context) error {
//		scoped, err := serviceopt.BindTenant(txCtx, uow, access)
//		if err != nil {
//			return err
//		}
//		return repo.CreateTodo(scoped, access.TenantID, todo)
//	})
//
// It fails closed: a canceled context, an invalid access value, a context
// outside a transaction, a closed transaction, a transaction of another
// database handle, or a transaction already bound to a different tenant all
// return an error and leave app.tenant_id unset.
func BindTenant(ctx context.Context, uow *store.UnitOfWork, access tenant.Access) (context.Context, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if uow == nil || uow.DB() == nil {
		return nil, errors.New("tenant scope: missing GORM connection")
	}
	tenantID, actorID := string(access.TenantID), string(access.ActorID)
	if tenantID == "" || strings.TrimSpace(tenantID) != tenantID || actorID == "" || strings.TrimSpace(actorID) != actorID {
		return nil, ErrInvalidTenantScope
	}
	tx, inTx, err := store.Work(ctx, uow.DB())
	if err != nil {
		return nil, err
	}
	if !inTx {
		return nil, ErrMissingTenantScope
	}
	if existing, ok := ctx.Value(tenantScopeKey{}).(*tenantScope); ok && existing != nil {
		if existing.access.TenantID != access.TenantID {
			return nil, ErrMismatchedTenantScope
		}
		return ctx, nil
	}
	if err := tx.Exec("SELECT set_config('app.tenant_id', ?, true)", tenantID).Error; err != nil {
		return nil, fmt.Errorf("bind tenant scope: %w", database.ClassifyError(ctx, err))
	}
	return context.WithValue(ctx, tenantScopeKey{}, &tenantScope{root: uow.DB(), access: access}), nil
}

// RequireTenant checks, for a repository holding root as its database handle,
// that ctx is inside an open transaction of that handle which BindTenant
// bound to tenantID. A repository calls it after store.Work reported inTx.
func RequireTenant(ctx context.Context, root *gorm.DB, tenantID tenant.TenantID) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	id := string(tenantID)
	if id == "" || strings.TrimSpace(id) != id {
		return ErrInvalidTenantScope
	}
	scope, ok := ctx.Value(tenantScopeKey{}).(*tenantScope)
	if !ok || scope == nil {
		return ErrMissingTenantScope
	}
	if scope.root != root {
		return store.ErrWrongDatabase
	}
	// store.Work reports a closed or foreign transaction.
	if _, inTx, err := store.Work(ctx, root); err != nil {
		return err
	} else if !inTx {
		return ErrMissingTenantScope
	}
	if scope.access.TenantID != tenantID {
		return ErrMismatchedTenantScope
	}
	return nil
}
