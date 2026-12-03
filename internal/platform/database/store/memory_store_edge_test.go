package store

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"
	"time"
)

const blockedWindow = 30 * time.Millisecond

func canceledContext(t *testing.T) context.Context {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	return ctx
}

// waitErr receives from ch or fails the test after a generous timeout.
func waitErr(t *testing.T, ch <-chan error) error {
	t.Helper()
	select {
	case err := <-ch:
		return err
	case <-time.After(5 * time.Second):
		t.Fatal("timed out (deadlock?)")
		return nil
	}
}

// assertUsable proves the store's lock was released by running a tx and a read.
func assertUsable(t *testing.T, s *Store) {
	t.Helper()
	done := make(chan error, 1)
	go func() {
		if err := s.WithinTx(context.Background(), func(context.Context) error { return nil }); err != nil {
			done <- err
			return
		}
		done <- s.Read(context.Background(), func() error { return nil })
	}()
	if err := waitErr(t, done); err != nil {
		t.Fatalf("store unusable: %v", err)
	}
}

func TestWithinTxContextAlreadyDone(t *testing.T) {
	s := NewStore()
	called := false
	err := s.WithinTx(canceledContext(t), func(context.Context) error { called = true; return nil })
	if !errors.Is(err, context.Canceled) || called {
		t.Fatalf("err=%v called=%v", err, called)
	}

	expired, cancel := context.WithDeadline(t.Context(), time.Now().Add(-time.Second))
	defer cancel()
	err = s.WithinTx(expired, func(context.Context) error { called = true; return nil })
	if !errors.Is(err, context.DeadlineExceeded) || called {
		t.Fatalf("err=%v called=%v", err, called)
	}
	assertUsable(t, s)
}

func TestWithinTxDeadlineDuringFnRollsBack(t *testing.T) {
	s := NewStore()
	rolledBack := false
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Millisecond)
	defer cancel()
	err := s.WithinTx(ctx, func(txCtx context.Context) error {
		if err := s.Write(txCtx, func(tx *Tx) error {
			tx.Undo(func() { rolledBack = true })
			return nil
		}); err != nil {
			return err
		}
		<-ctx.Done()
		return nil
	})
	if !errors.Is(err, context.DeadlineExceeded) || !rolledBack {
		t.Fatalf("err=%v rolledBack=%v", err, rolledBack)
	}
}

func TestWithinTxUndoRunsInReverseOrderOnlyOnFailure(t *testing.T) {
	s := NewStore()
	var order []int
	register := func(ctx context.Context, n int) error {
		return s.Write(ctx, func(tx *Tx) error {
			tx.Undo(func() { order = append(order, n) })
			return nil
		})
	}
	boom := errors.New("boom")

	err := s.WithinTx(t.Context(), func(ctx context.Context) error {
		for n := 1; n <= 3; n++ {
			if err := register(ctx, n); err != nil {
				return err
			}
		}
		return boom
	})
	if err != boom { //nolint:errorlint // must be returned unwrapped
		t.Fatalf("err=%v, want exact fn error", err)
	}
	if want := []int{3, 2, 1}; !slices.Equal(order, want) {
		t.Fatalf("undo order %v, want %v", order, want)
	}

	order = nil
	err = s.WithinTx(t.Context(), func(ctx context.Context) error { return register(ctx, 1) })
	if err != nil || len(order) != 0 {
		t.Fatalf("commit must not undo: err=%v order=%v", err, order)
	}
}

func TestWriteOutsideTransactionIsAtomic(t *testing.T) {
	s := NewStore()
	value := "initial"
	set := func(ctx context.Context, v string, fail error) error {
		return s.Write(ctx, func(tx *Tx) error {
			old := value
			value = v
			tx.Undo(func() { value = old })
			return fail
		})
	}

	if err := set(t.Context(), "committed", nil); err != nil || value != "committed" {
		t.Fatalf("commit: err=%v value=%q", err, value)
	}
	boom := errors.New("boom")
	if err := set(t.Context(), "discarded", boom); !errors.Is(err, boom) || value != "committed" {
		t.Fatalf("rollback: err=%v value=%q", err, value)
	}
	if err := set(canceledContext(t), "never", nil); !errors.Is(err, context.Canceled) || value != "committed" {
		t.Fatalf("canceled: err=%v value=%q", err, value)
	}
	assertUsable(t, s)
}

func TestWriteInsideTransactionDoesNotDeadlock(t *testing.T) {
	s := NewStore()
	done := make(chan error, 1)
	go func() {
		done <- s.WithinTx(context.Background(), func(ctx context.Context) error {
			for range 3 {
				if err := s.Write(ctx, func(*Tx) error { return nil }); err != nil {
					return err
				}
				if err := s.Read(ctx, func() error { return nil }); err != nil {
					return err
				}
			}
			return nil
		})
	}()
	if err := waitErr(t, done); err != nil {
		t.Fatal(err)
	}
}

func TestWriteInsideTransactionPropagatesError(t *testing.T) {
	s := NewStore()
	boom := errors.New("boom")
	undone := false
	err := s.WithinTx(t.Context(), func(ctx context.Context) error {
		return s.Write(ctx, func(tx *Tx) error {
			tx.Undo(func() { undone = true })
			return boom
		})
	})
	if !errors.Is(err, boom) || !undone {
		t.Fatalf("err=%v undone=%v", err, undone)
	}
}

func TestReadErrorPaths(t *testing.T) {
	s, other := NewStore(), NewStore()
	boom := errors.New("boom")

	t.Run("propagates fn error", func(t *testing.T) {
		if err := s.Read(t.Context(), func() error { return boom }); !errors.Is(err, boom) {
			t.Fatalf("err=%v", err)
		}
	})
	t.Run("canceled context skips fn", func(t *testing.T) {
		called := false
		err := s.Read(canceledContext(t), func() error { called = true; return nil })
		if !errors.Is(err, context.Canceled) || called {
			t.Fatalf("err=%v called=%v", err, called)
		}
		assertUsable(t, s)
	})
	t.Run("inside transaction sees uncommitted state", func(t *testing.T) {
		state := ""
		err := s.WithinTx(t.Context(), func(ctx context.Context) error {
			if err := s.Write(ctx, func(tx *Tx) error {
				state = "pending"
				tx.Undo(func() { state = "" })
				return nil
			}); err != nil {
				return err
			}
			var seen string
			if err := s.Read(ctx, func() error { seen = state; return nil }); err != nil {
				return err
			}
			if seen != "pending" {
				t.Errorf("read in tx saw %q", seen)
			}
			return nil
		})
		if err != nil || state != "pending" {
			t.Fatalf("err=%v state=%q", err, state)
		}
	})
	t.Run("wrong store", func(t *testing.T) {
		err := s.WithinTx(t.Context(), func(ctx context.Context) error {
			called := false
			err := other.Read(ctx, func() error { called = true; return nil })
			if !errors.Is(err, ErrWrongStore) || called {
				t.Errorf("err=%v called=%v", err, called)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	})
	t.Run("closed transaction", func(t *testing.T) {
		var escaped context.Context
		_ = s.WithinTx(t.Context(), func(ctx context.Context) error { escaped = ctx; return nil })
		called := false
		err := s.Read(escaped, func() error { called = true; return nil })
		if !errors.Is(err, ErrTxClosed) || called {
			t.Fatalf("err=%v called=%v", err, called)
		}
	})
	t.Run("canceled inside transaction", func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		err := s.WithinTx(ctx, func(txCtx context.Context) error {
			cancel()
			return s.Read(txCtx, func() error { t.Error("fn ran after cancel"); return nil })
		})
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("err=%v", err)
		}
	})
}

func TestWriteInsideTransactionRejectsCanceledAndEscaped(t *testing.T) {
	s := NewStore()
	ctx, cancel := context.WithCancel(t.Context())
	err := s.WithinTx(ctx, func(txCtx context.Context) error {
		cancel()
		return s.Write(txCtx, func(*Tx) error { t.Error("fn ran after cancel"); return nil })
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err=%v", err)
	}
	assertUsable(t, s)
}

func TestWithinTxOnAnotherStoreIsNested(t *testing.T) {
	a, b := NewStore(), NewStore()
	err := a.WithinTx(t.Context(), func(ctx context.Context) error {
		return b.WithinTx(ctx, func(context.Context) error { t.Error("fn ran"); return nil })
	})
	if !errors.Is(err, ErrNestedTx) {
		t.Fatalf("err=%v", err)
	}
	assertUsable(t, a)
	assertUsable(t, b)
}

func TestSentinelErrorsAreDistinct(t *testing.T) {
	errs := []error{ErrNestedTx, ErrWrongStore, ErrTxClosed}
	for i, a := range errs {
		if a.Error() == "" {
			t.Errorf("error %d has empty message", i)
		}
		for j, b := range errs {
			if i != j && errors.Is(a, b) {
				t.Errorf("errors %d and %d are not distinct", i, j)
			}
		}
	}
}

func TestLockOutsideTransactionHonorsCancellation(t *testing.T) {
	for _, write := range []bool{false, true} {
		s := NewStore()
		tx, unlock, err := s.lock(canceledContext(t), write)
		if !errors.Is(err, context.Canceled) || tx != nil || unlock != nil {
			t.Fatalf("write=%v: tx=%v unlock=%v err=%v", write, tx, unlock != nil, err)
		}
		if !s.mu.TryLock() {
			t.Fatalf("write=%v: lock leaked after cancellation", write)
		}
		s.mu.Unlock()

		_, unlock, err = s.lock(t.Context(), write)
		if err != nil || unlock == nil {
			t.Fatalf("write=%v: err=%v", write, err)
		}
		if s.mu.TryLock() {
			t.Fatalf("write=%v: lock not held", write)
		}
		unlock()
		if !s.mu.TryLock() {
			t.Fatalf("write=%v: unlock did not release", write)
		}
		s.mu.Unlock()
	}
}

func TestReadCanceledWhileWaitingReleasesLock(t *testing.T) {
	s := NewStore()
	holding, release := make(chan struct{}), make(chan struct{})
	txDone := make(chan error, 1)
	go func() {
		txDone <- s.WithinTx(context.Background(), func(context.Context) error {
			close(holding)
			<-release
			return nil
		})
	}()
	<-holding

	ctx, cancel := context.WithCancel(t.Context())
	readDone := make(chan error, 1)
	called := false
	go func() { readDone <- s.Read(ctx, func() error { called = true; return nil }) }()

	select {
	case err := <-readDone:
		t.Fatalf("read finished while tx active: %v", err)
	case <-time.After(blockedWindow):
	}
	cancel()
	close(release)

	if err := waitErr(t, txDone); err != nil {
		t.Fatal(err)
	}
	if err := waitErr(t, readDone); !errors.Is(err, context.Canceled) || called {
		t.Fatalf("err=%v called=%v", err, called)
	}
	assertUsable(t, s)
}

func TestTransactionBlocksOtherWriters(t *testing.T) {
	s := NewStore()
	value := 0
	holding, release := make(chan struct{}), make(chan struct{})
	txDone := make(chan error, 1)
	go func() {
		txDone <- s.WithinTx(context.Background(), func(ctx context.Context) error {
			if err := s.Write(ctx, func(tx *Tx) error {
				value = 1
				tx.Undo(func() { value = 0 })
				return nil
			}); err != nil {
				return err
			}
			close(holding)
			<-release
			return errors.New("abort")
		})
	}()
	<-holding

	var seen int
	writeDone := make(chan error, 1)
	go func() {
		writeDone <- s.Write(context.Background(), func(tx *Tx) error {
			seen = value
			return nil
		})
	}()
	select {
	case err := <-writeDone:
		t.Fatalf("write ran during tx: %v", err)
	case <-time.After(blockedWindow):
	}
	close(release)
	if err := waitErr(t, txDone); err == nil {
		t.Fatal("expected abort error")
	}
	if err := waitErr(t, writeDone); err != nil {
		t.Fatal(err)
	}
	if seen != 0 {
		t.Fatalf("writer saw rolled-back value %d", seen)
	}
}

func TestReadersRunConcurrently(t *testing.T) {
	s := NewStore()
	const readers = 4
	var arrived sync.WaitGroup
	arrived.Add(readers)
	proceed := make(chan struct{})
	go func() { arrived.Wait(); close(proceed) }()

	errs := make(chan error, readers)
	for range readers {
		go func() {
			errs <- s.Read(context.Background(), func() error {
				arrived.Done()
				select {
				case <-proceed:
					return nil
				case <-time.After(5 * time.Second):
					return errors.New("readers were serialized")
				}
			})
		}()
	}
	for range readers {
		if err := waitErr(t, errs); err != nil {
			t.Fatal(err)
		}
	}
}

func TestStoreUsableAfterPanics(t *testing.T) {
	s := NewStore()
	value := "orig"
	mustPanic := func(name string, fn func()) {
		t.Helper()
		defer func() {
			if recover() == nil {
				t.Errorf("%s: expected panic", name)
			}
		}()
		fn()
	}

	mustPanic("write", func() {
		_ = s.Write(t.Context(), func(tx *Tx) error {
			value = "changed"
			tx.Undo(func() { value = "orig" })
			panic("boom")
		})
	})
	mustPanic("within tx", func() {
		_ = s.WithinTx(t.Context(), func(ctx context.Context) error {
			_ = s.Write(ctx, func(tx *Tx) error {
				value = "changed"
				tx.Undo(func() { value = "orig" })
				return nil
			})
			panic("boom")
		})
	})
	mustPanic("read", func() {
		_ = s.Read(t.Context(), func() error { panic("boom") })
	})

	if value != "orig" {
		t.Fatalf("value=%q, panic did not roll back", value)
	}
	assertUsable(t, s)
}

func TestConcurrentTransactionsAreAtomicAndIsolated(t *testing.T) {
	s := NewStore()
	a, b := 100, 0 // invariant: a+b == 100
	transfer := func(ctx context.Context, n int, fail bool) error {
		return s.WithinTx(ctx, func(ctx context.Context) error {
			if err := s.Write(ctx, func(tx *Tx) error {
				a -= n
				tx.Undo(func() { a += n })
				return nil
			}); err != nil {
				return err
			}
			if fail {
				return errors.New("fail between debit and credit")
			}
			return s.Write(ctx, func(tx *Tx) error {
				b += n
				tx.Undo(func() { b -= n })
				return nil
			})
		})
	}

	var wg sync.WaitGroup
	for i := range 40 {
		wg.Add(2)
		go func() {
			defer wg.Done()
			_ = transfer(context.Background(), 1, i%4 == 0)
		}()
		go func() {
			defer wg.Done()
			err := s.Read(context.Background(), func() error {
				if a+b != 100 {
					t.Errorf("observed torn state a=%d b=%d", a, b)
				}
				return nil
			})
			if err != nil {
				t.Errorf("read: %v", err)
			}
		}()
	}
	wg.Wait()

	if a+b != 100 || b != 30 { // 10 of 40 transfers fail (i%4==0)
		t.Fatalf("a=%d b=%d", a, b)
	}
}
