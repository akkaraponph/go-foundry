//go:build integration

package integration_test

import (
	"context"
	"errors"
	"sync"
	"testing"

	"golang-hexagonal-base/internal/platform/database/store"
)

// These tests exercise the PostgreSQL unit of work against a real server using
// the non-owner, non-BYPASSRLS runtime role.

func newScratchTable(t *testing.T, env testDBEnv, ddl string) {
	t.Helper()
	if err := env.MigratorDB.WithContext(t.Context()).Exec(ddl).Error; err != nil {
		t.Fatalf("create scratch table: %v", err)
	}
}

func countRows(t *testing.T, env testDBEnv, table string) int64 {
	t.Helper()
	var n int64
	if err := env.MigratorDB.WithContext(t.Context()).Raw("SELECT count(*) FROM " + table).Scan(&n).Error; err != nil {
		t.Fatalf("count %s: %v", table, err)
	}
	return n
}

func TestUnitOfWorkCommitRollbackPanicAndCancellation(t *testing.T) {
	env := newIsolatedDB(t, false)
	newScratchTable(t, env, `CREATE TABLE uow_items (id text PRIMARY KEY)`)
	uow := store.NewUnitOfWork(env.RuntimeDB)
	insert := func(ctx context.Context, id string) error {
		tx, inTx, err := store.Work(ctx, uow.DB())
		if err != nil {
			return err
		}
		if !inTx {
			return errors.New("expected a transaction")
		}
		return tx.Exec("INSERT INTO uow_items (id) VALUES (?)", id).Error
	}

	// Commit.
	if err := uow.UnitOfWork(t.Context(), func(ctx context.Context) error { return insert(ctx, "committed") }); err != nil {
		t.Fatal(err)
	}
	if got := countRows(t, env, "uow_items"); got != 1 {
		t.Fatalf("rows after commit = %d, want 1", got)
	}

	// A callback error rolls back and is returned unchanged.
	boom := errors.New("boom")
	if err := uow.UnitOfWork(t.Context(), func(ctx context.Context) error {
		if err := insert(ctx, "rolled-back"); err != nil {
			return err
		}
		return boom
	}); !errors.Is(err, boom) {
		t.Fatalf("callback error = %v, want %v", err, boom)
	}

	// A panic rolls back and propagates.
	func() {
		defer func() {
			if recover() == nil {
				t.Error("panic was swallowed")
			}
		}()
		_ = uow.UnitOfWork(t.Context(), func(ctx context.Context) error {
			if err := insert(ctx, "panicked"); err != nil {
				return err
			}
			panic("callback panic")
		})
	}()

	// A context canceled during the callback rolls back, even when the callback succeeds.
	cancelCtx, cancel := context.WithCancel(t.Context())
	if err := uow.UnitOfWork(cancelCtx, func(ctx context.Context) error {
		if err := insert(ctx, "canceled"); err != nil {
			return err
		}
		cancel()
		return nil
	}); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled callback = %v, want context.Canceled", err)
	}

	// An already canceled context never starts the callback.
	called := false
	if err := uow.UnitOfWork(cancelCtx, func(context.Context) error { called = true; return nil }); !errors.Is(err, context.Canceled) || called {
		t.Fatalf("pre-canceled = (%v, called %v)", err, called)
	}

	if got := countRows(t, env, "uow_items"); got != 1 {
		t.Fatalf("rows after rollbacks = %d, want only the committed row", got)
	}

	// The pool is usable afterwards and holds no leaked transaction.
	if err := uow.UnitOfWork(t.Context(), func(ctx context.Context) error { return insert(ctx, "after") }); err != nil {
		t.Fatal(err)
	}
	if got := countRows(t, env, "uow_items"); got != 2 {
		t.Fatalf("rows = %d, want 2", got)
	}

	// Argument validation.
	if err := uow.UnitOfWork(t.Context(), nil); err == nil {
		t.Error("nil callback accepted")
	}
	if err := (*store.UnitOfWork)(nil).UnitOfWork(t.Context(), func(context.Context) error { return nil }); err == nil {
		t.Error("nil unit of work accepted")
	}
}

func TestUnitOfWorkCommitTimeErrorRollsBackEverything(t *testing.T) {
	env := newIsolatedDB(t, false)
	// A deferred constraint is checked only at COMMIT, so the callback succeeds
	// and the commit itself fails.
	newScratchTable(t, env, `CREATE TABLE uow_deferred (v int, CONSTRAINT uow_deferred_v UNIQUE (v) DEFERRABLE INITIALLY DEFERRED)`)
	uow := store.NewUnitOfWork(env.RuntimeDB)

	err := uow.UnitOfWork(t.Context(), func(ctx context.Context) error {
		tx, _, err := store.Work(ctx, uow.DB())
		if err != nil {
			return err
		}
		if err := tx.Exec("INSERT INTO uow_deferred (v) VALUES (1)").Error; err != nil {
			return err
		}
		return tx.Exec("INSERT INTO uow_deferred (v) VALUES (1)").Error
	})
	if err == nil {
		t.Fatal("commit with a violated deferred constraint succeeded")
	}
	if got := countRows(t, env, "uow_deferred"); got != 0 {
		t.Fatalf("rows after failed commit = %d, want 0", got)
	}
}

func TestUnitOfWorkRejectsNestedClosedAndForeignHandles(t *testing.T) {
	env := newIsolatedDB(t, false)
	other := newIsolatedDB(t, false)
	uow := store.NewUnitOfWork(env.RuntimeDB)
	otherUOW := store.NewUnitOfWork(other.RuntimeDB)

	var escaped context.Context
	if err := uow.UnitOfWork(t.Context(), func(ctx context.Context) error {
		escaped = ctx
		if err := uow.UnitOfWork(ctx, func(context.Context) error { return nil }); !errors.Is(err, store.ErrNestedTransaction) {
			t.Errorf("nested same unit of work = %v, want ErrNestedTransaction", err)
		}
		if err := otherUOW.UnitOfWork(ctx, func(context.Context) error { return nil }); !errors.Is(err, store.ErrNestedTransaction) {
			t.Errorf("nested other unit of work = %v, want ErrNestedTransaction", err)
		}
		if _, _, err := store.Work(ctx, other.RuntimeDB); !errors.Is(err, store.ErrWrongDatabase) {
			t.Errorf("foreign handle = %v, want ErrWrongDatabase", err)
		}
		if _, inTx, err := store.Work(ctx, uow.DB()); err != nil || !inTx {
			t.Errorf("own handle = (inTx %v, %v), want an open transaction", inTx, err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	// A context that outlives its transaction fails closed instead of
	// silently using the root connection.
	if _, _, err := store.Work(escaped, uow.DB()); !errors.Is(err, store.ErrTransactionClosed) {
		t.Fatalf("escaped context = %v, want ErrTransactionClosed", err)
	}
	// Outside any transaction Work hands out a plain connection.
	if conn, inTx, err := store.Work(t.Context(), uow.DB()); err != nil || inTx || conn == nil {
		t.Fatalf("outside a transaction = (%v, inTx %v, %v)", conn, inTx, err)
	}
	if _, _, err := store.Work(t.Context(), nil); err == nil {
		t.Error("nil root accepted")
	}
}

// Many sessions increment one row. Without a database lock the read-modify-write
// would lose updates; SELECT ... FOR UPDATE serializes them across connections.
func TestUnitOfWorkRowLockPreventsLostUpdates(t *testing.T) {
	env := newIsolatedDB(t, false)
	newScratchTable(t, env, `CREATE TABLE uow_counter (id int PRIMARY KEY, n int NOT NULL)`)
	if err := env.MigratorDB.WithContext(t.Context()).Exec(`INSERT INTO uow_counter VALUES (1, 0)`).Error; err != nil {
		t.Fatal(err)
	}
	uow := store.NewUnitOfWork(env.RuntimeDB)

	const workers = 12
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for range workers {
		wg.Go(func() {
			errs <- uow.UnitOfWork(t.Context(), func(ctx context.Context) error {
				tx, _, err := store.Work(ctx, uow.DB())
				if err != nil {
					return err
				}
				var n int
				if err := tx.Raw(`SELECT n FROM uow_counter WHERE id = 1 FOR UPDATE`).Scan(&n).Error; err != nil {
					return err
				}
				return tx.Exec(`UPDATE uow_counter SET n = ? WHERE id = 1`, n+1).Error
			})
		})
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	var final int
	if err := env.MigratorDB.WithContext(t.Context()).Raw(`SELECT n FROM uow_counter WHERE id = 1`).Scan(&final).Error; err != nil {
		t.Fatal(err)
	}
	if final != workers {
		t.Fatalf("counter = %d, want %d (lost updates)", final, workers)
	}
}
