package store

import (
	"context"
	"errors"
	"sync"

	apperrors "golang-hexagonal-base/internal/shared/errors"

	"gorm.io/gorm"
)

var (
	ErrNestedTransaction = apperrors.Internal("database.nested_tx", "nested database transaction")
	ErrTransactionClosed = apperrors.Internal("database.tx_closed", "database transaction closed")
	ErrWrongDatabase     = apperrors.Internal("database.wrong_handle", "transaction belongs to another database handle")
	ErrMissingControlTx  = apperrors.Internal("database.missing_control_tx", "operation requires an active control transaction")
)

type (
	controlTxKey struct{}
)

type controlTxState struct {
	mu     sync.Mutex
	root   *gorm.DB
	tx     *gorm.DB
	active bool
}

// UnitOfWork is the single transaction standard. A service holds it and runs
// each use case in one PostgreSQL transaction with UnitOfWork; repositories
// resolve their connection through Work and the same root handle.
type UnitOfWork struct {
	db *gorm.DB
}

// NewUnitOfWork constructs a PostgreSQL control-plane unit of work.
func NewUnitOfWork(db *gorm.DB) *UnitOfWork {
	return &UnitOfWork{db: db}
}

// DB returns the root GORM handle this unit of work opens transactions on.
// Pass it to Work so repositories always resolve the same handle the
// unit of work uses; do not run queries on it directly inside UnitOfWork.
func (t *UnitOfWork) DB() *gorm.DB {
	if t == nil {
		return nil
	}
	return t.db
}

// UnitOfWork executes fn inside a PostgreSQL transaction. Nested transactions are rejected.
func (t *UnitOfWork) UnitOfWork(ctx context.Context, fn func(context.Context) error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if t == nil || t.db == nil {
		return errors.New("within tx: missing GORM connection")
	}
	if fn == nil {
		return errors.New("within tx: missing callback")
	}
	if ctx.Value(controlTxKey{}) != nil {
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
// UnitOfWork, or root.WithContext(ctx) otherwise. It rejects closed or foreign handles.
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
