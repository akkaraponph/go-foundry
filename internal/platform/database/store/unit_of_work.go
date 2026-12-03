package store

import (
	"context"
	"errors"
	"math/rand/v2"
	"sync"
	"time"

	apperrors "go-foundry/internal/shared/errors"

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

	var callbackErr error
	err := t.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := ctx.Err(); err != nil {
			callbackErr = err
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
			callbackErr = err
			return err
		}
		if err := ctx.Err(); err != nil {
			callbackErr = err
			return err
		}
		return nil
	})
	if err != nil && callbackErr == nil {
		return WrapGORMError(err)
	}
	return err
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

// RetryPolicy bounds Retry. Zero fields fall back to DefaultRetryPolicy.
type RetryPolicy struct {
	// MaxAttempts is the total number of calls to fn, including the first.
	MaxAttempts int
	// BaseDelay is the backoff ceiling after the first failure; it doubles
	// on each further failure up to MaxDelay. The actual wait is a random
	// value between zero and that ceiling (full jitter).
	BaseDelay time.Duration
	MaxDelay  time.Duration
}

// DefaultRetryPolicy is used by Retry.
var DefaultRetryPolicy = RetryPolicy{MaxAttempts: 3, BaseDelay: 20 * time.Millisecond, MaxDelay: 200 * time.Millisecond}

// Retry calls fn and calls it again, with jittered exponential backoff, when
// PostgreSQL aborted the transaction in a way that a fresh attempt can
// resolve: a deadlock (40P01) or a serialization failure (40001), reported as
// apperrors.ErrRepositoryRetryTransaction. Any other error, including a
// connection loss during COMMIT whose outcome is unknown, is returned
// immediately and never retried.
//
// A service opts in explicitly and wraps the whole unit of work, so every
// attempt gets a fresh transaction:
//
//	err := store.Retry(ctx, func(ctx context.Context) error {
//		return s.uow.UnitOfWork(ctx, func(txCtx context.Context) error {
//			...
//		})
//	})
//
// Only wrap a use case that is safe to run more than once: assign result
// variables inside the callback so a failed attempt leaves nothing behind, do
// no external I/O inside it, and publish events after Retry returns nil.
// Retry refuses to run inside a transaction (ErrNestedTransaction), since an
// aborted transaction cannot be continued. It stops waiting as soon as ctx is
// done. When attempts run out it returns the last error.
func Retry(ctx context.Context, fn func(context.Context) error) error {
	return RetryWith(ctx, DefaultRetryPolicy, fn)
}

// RetryWith is Retry with an explicit policy.
func RetryWith(ctx context.Context, policy RetryPolicy, fn func(context.Context) error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if fn == nil {
		return errors.New("retry: missing callback")
	}
	if ctx.Value(controlTxKey{}) != nil {
		return ErrNestedTransaction
	}
	if policy.MaxAttempts < 1 {
		policy.MaxAttempts = DefaultRetryPolicy.MaxAttempts
	}
	if policy.BaseDelay <= 0 {
		policy.BaseDelay = DefaultRetryPolicy.BaseDelay
	}
	if policy.MaxDelay < policy.BaseDelay {
		policy.MaxDelay = max(policy.BaseDelay, DefaultRetryPolicy.MaxDelay)
	}

	ceiling := policy.BaseDelay
	for attempt := 1; ; attempt++ {
		err := fn(ctx)
		if err == nil || attempt >= policy.MaxAttempts || !isRetryable(err) {
			return err
		}
		timer := time.NewTimer(rand.N(ceiling + 1))
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
		ceiling = min(ceiling*2, policy.MaxDelay)
	}
}

func isRetryable(err error) bool {
	return errors.Is(WrapGORMError(err), apperrors.ErrRepositoryRetryTransaction)
}
