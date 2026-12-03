package store

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"

	tenant "golang-hexagonal-base/internal/modules/tenant/domain"
	"golang-hexagonal-base/internal/platform/database"
	apperrors "golang-hexagonal-base/internal/shared/errors"
	"gorm.io/gorm"
)

var (
	ErrNestedTransaction     = apperrors.Internal("database.nested_tx", "nested database transaction")
	ErrTransactionClosed     = apperrors.Internal("database.tx_closed", "database transaction closed")
	ErrWrongDatabase         = apperrors.Internal("database.wrong_handle", "transaction belongs to another database handle")
	ErrMissingControlTx      = apperrors.Internal("database.missing_control_tx", "operation requires an active control transaction")
	ErrMissingTenantScope    = apperrors.Internal("database.missing_tenant_scope", "operation requires an active WithinTenant scope")
	ErrInvalidTenantScope    = apperrors.Internal("database.invalid_tenant_scope", "invalid tenant access scope")
	ErrMismatchedTenantScope = apperrors.Internal("database.mismatched_tenant_scope", "repository tenant does not match active transaction scope")
)

type (
	controlTxKey struct{}
	scopedTxKey  struct{}
)

type controlTxState struct {
	mu     sync.Mutex
	root   *gorm.DB
	tx     *gorm.DB
	active bool
}

type scopedTxState struct {
	mu     sync.Mutex
	root   *gorm.DB
	tx     *gorm.DB
	access tenant.Access
	active bool
}

// UnitOfWork runs control-plane operations in a single PostgreSQL transaction,
// satisfying ports.UnitOfWork.
type UnitOfWork struct {
	db *gorm.DB
}

// NewUnitOfWork constructs a PostgreSQL control-plane unit of work.
func NewUnitOfWork(db *gorm.DB) *UnitOfWork {
	return &UnitOfWork{db: db}
}

// DB returns the root GORM handle this unit of work opens transactions on.
// Pass it to Work so repositories always resolve the same handle the
// unit of work uses; do not run queries on it directly inside WithinTx.
func (t *UnitOfWork) DB() *gorm.DB {
	if t == nil {
		return nil
	}
	return t.db
}

// WithinTx executes fn inside a PostgreSQL transaction. Nested transactions are rejected.
func (t *UnitOfWork) WithinTx(ctx context.Context, fn func(context.Context) error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if t == nil || t.db == nil {
		return errors.New("within tx: missing GORM connection")
	}
	if fn == nil {
		return errors.New("within tx: missing callback")
	}
	if ctx.Value(controlTxKey{}) != nil || ctx.Value(scopedTxKey{}) != nil {
		return ErrNestedTransaction
	}

	return t.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		state := &controlTxState{root: t.db, tx: tx, active: true}
		defer func() {
			state.mu.Lock()
			state.active = false
			state.mu.Unlock()
		}()
		txCtx := context.WithValue(ctx, controlTxKey{}, state)
		if err := fn(txCtx); err != nil {
			return err
		}
		return ctx.Err()
	})
}

// Work returns the active control transaction handle when ctx is inside
// WithinTx, or root.WithContext(ctx) otherwise. It rejects closed or foreign handles.
func Work(ctx context.Context, root *gorm.DB) (conn *gorm.DB, inTx bool, err error) {
	if err := ctx.Err(); err != nil {
		return nil, false, err
	}
	if root == nil {
		return nil, false, errors.New("control connection: missing GORM connection")
	}
	raw := ctx.Value(controlTxKey{})
	if raw == nil {
		return root.WithContext(ctx), false, nil
	}
	state, ok := raw.(*controlTxState)
	if !ok || state == nil {
		return nil, false, ErrMissingControlTx
	}
	state.mu.Lock()
	defer state.mu.Unlock()
	if state.root != root {
		return nil, false, ErrWrongDatabase
	}
	if !state.active {
		return nil, false, ErrTransactionClosed
	}
	return state.tx.WithContext(ctx), true, nil
}

// TenantUnitOfWork executes tenant-scoped data operations inside a PostgreSQL
// transaction with transaction-local app.tenant_id bound via set_config.
type TenantUnitOfWork struct {
	db *gorm.DB
}

// NewTenantUnitOfWork constructs a PostgreSQL tenant-scoped unit of work.
func NewTenantUnitOfWork(db *gorm.DB) *TenantUnitOfWork {
	return &TenantUnitOfWork{db: db}
}

// DB returns the root GORM handle this unit of work opens tenant transactions on.
// Pass it to ScopedTx so repositories always resolve the same handle the
// unit of work uses; do not run queries on it directly inside WithinTenant.
func (t *TenantUnitOfWork) DB() *gorm.DB {
	if t == nil {
		return nil
	}
	return t.db
}

// WithinTenant opens a transaction, binds app.tenant_id locally to that
// transaction, and runs fn with the scoped transaction context.
func (t *TenantUnitOfWork) WithinTenant(ctx context.Context, access tenant.Access, fn func(context.Context) error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if t == nil || t.db == nil {
		return errors.New("within tenant: missing GORM connection")
	}
	if fn == nil {
		return errors.New("within tenant: missing callback")
	}
	tenantRaw := string(access.TenantID)
	actorRaw := string(access.ActorID)
	if tenantRaw == "" || strings.TrimSpace(tenantRaw) != tenantRaw ||
		actorRaw == "" || strings.TrimSpace(actorRaw) != actorRaw {
		return ErrInvalidTenantScope
	}
	if ctx.Value(scopedTxKey{}) != nil || ctx.Value(controlTxKey{}) != nil {
		return ErrNestedTransaction
	}

	return t.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := tx.WithContext(ctx).Exec(
			"SELECT set_config('app.tenant_id', ?, true)",
			tenantRaw,
		).Error; err != nil {
			return fmt.Errorf("bind tenant scope: %w", database.ClassifyError(ctx, err))
		}
		state := &scopedTxState{root: t.db, tx: tx, access: access, active: true}
		defer func() {
			state.mu.Lock()
			state.active = false
			state.mu.Unlock()
		}()
		txCtx := context.WithValue(ctx, scopedTxKey{}, state)
		if err := fn(txCtx); err != nil {
			return err
		}
		return ctx.Err()
	})
}

// ScopedTx extracts the active tenant-scoped transaction handle for tenantID.
// It never falls back to the root connection and rejects missing, closed,
// foreign-handle, or mismatched tenant scopes.
func ScopedTx(ctx context.Context, root *gorm.DB, tenantID tenant.TenantID) (*gorm.DB, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if root == nil {
		return nil, errors.New("scoped tx: missing GORM connection")
	}
	target := string(tenantID)
	if target == "" || strings.TrimSpace(target) != target {
		return nil, ErrInvalidTenantScope
	}
	raw := ctx.Value(scopedTxKey{})
	state, ok := raw.(*scopedTxState)
	if !ok || state == nil {
		return nil, ErrMissingTenantScope
	}
	state.mu.Lock()
	defer state.mu.Unlock()
	if state.root != root {
		return nil, ErrWrongDatabase
	}
	if !state.active {
		return nil, ErrTransactionClosed
	}
	if state.access.TenantID != tenantID {
		return nil, ErrMismatchedTenantScope
	}
	return state.tx.WithContext(ctx), nil
}
