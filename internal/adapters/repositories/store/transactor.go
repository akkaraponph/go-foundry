package store

import (
	"context"
	"errors"
	"sync"
)

var (
	ErrNestedTx   = errors.New("nested store transaction")
	ErrWrongStore = errors.New("transaction belongs to another store")
	ErrTxClosed   = errors.New("store transaction closed")
)

type transactionKey struct{}

// Tx records inverse operations while the store holds its write lock.
type Tx struct {
	mu     sync.Mutex
	store  *Store
	undo   []func()
	active bool
}

// Undo registers an inverse operation for a mutation made by a feature repository.
// Register it immediately after the mutation, while inside Store.Write.
func (tx *Tx) Undo(fn func()) { tx.undo = append(tx.undo, fn) }

// Store coordinates repositories bound to it. A transaction blocks other
// access to those repositories until it commits or rolls back.
type Store struct{ mu sync.RWMutex }

func NewStore() *Store { return &Store{} }

// WithinTx runs fn atomically across repositories sharing this Store.
// Pass the supplied context to repository calls. Nested transactions are
// rejected. Do not start concurrent work or perform external I/O in fn.
func (s *Store) WithinTx(ctx context.Context, fn func(context.Context) error) (err error) {
	if err := ctx.Err(); err != nil {
		return err
	}
	if ctx.Value(transactionKey{}) != nil {
		return ErrNestedTx
	}
	s.mu.Lock()
	tx := &Tx{store: s, active: true}
	committed := false
	defer func() {
		tx.mu.Lock()
		if !committed {
			for i := len(tx.undo) - 1; i >= 0; i-- {
				tx.undo[i]()
			}
		}
		tx.active = false
		tx.mu.Unlock()
		s.mu.Unlock()
	}()
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := fn(context.WithValue(ctx, transactionKey{}, tx)); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	committed = true
	return nil
}

// Read runs a feature-owned read under the store's read lock.
func (s *Store) Read(ctx context.Context, fn func() error) error {
	_, unlock, err := s.lock(ctx, false)
	if err != nil {
		return err
	}
	defer unlock()
	return fn()
}

// Write runs a feature-owned mutation atomically. Repositories must register
// an inverse operation for every mutation through Tx.Undo.
func (s *Store) Write(ctx context.Context, fn func(*Tx) error) error {
	if ctx.Value(transactionKey{}) == nil {
		return s.WithinTx(ctx, func(txCtx context.Context) error { return s.Write(txCtx, fn) })
	}
	tx, unlock, err := s.lock(ctx, true)
	if err != nil {
		return err
	}
	defer unlock()
	return fn(tx)
}

func (s *Store) lock(ctx context.Context, write bool) (*Tx, func(), error) {
	if tx, ok := ctx.Value(transactionKey{}).(*Tx); ok {
		if tx.store != s {
			return nil, nil, ErrWrongStore
		}
		tx.mu.Lock()
		if !tx.active {
			tx.mu.Unlock()
			return nil, nil, ErrTxClosed
		}
		if err := ctx.Err(); err != nil {
			tx.mu.Unlock()
			return nil, nil, err
		}
		return tx, tx.mu.Unlock, nil
	}
	if write {
		s.mu.Lock()
	} else {
		s.mu.RLock()
	}
	if err := ctx.Err(); err != nil {
		if write {
			s.mu.Unlock()
		} else {
			s.mu.RUnlock()
		}
		return nil, nil, err
	}
	if write {
		return nil, s.mu.Unlock, nil
	}
	return nil, s.mu.RUnlock, nil
}
