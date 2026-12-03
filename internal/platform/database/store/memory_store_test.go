package store

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"
)

func TestWithinTxCommitRollbackAndCancellation(t *testing.T) {
	shared := NewStore()
	first := map[string]string{}
	second := map[string]string{}
	put := func(ctx context.Context, records map[string]string, value string) error {
		return shared.Write(ctx, func(tx *Tx) error {
			old, existed := records["key"]
			records["key"] = value
			tx.Undo(func() {
				if existed {
					records["key"] = old
				} else {
					delete(records, "key")
				}
			})
			return nil
		})
	}
	failed := errors.New("failed")
	err := shared.WithinTx(t.Context(), func(ctx context.Context) error {
		if err := put(ctx, first, "a"); err != nil {
			return err
		}
		if err := put(ctx, second, "b"); err != nil {
			return err
		}
		return failed
	})
	if !errors.Is(err, failed) || len(first) != 0 || len(second) != 0 {
		t.Fatalf("rollback: %v, %v, %v", err, first, second)
	}
	err = shared.WithinTx(t.Context(), func(ctx context.Context) error {
		if err := put(ctx, first, "a"); err != nil {
			return err
		}
		return put(ctx, second, "b")
	})
	if err != nil || first["key"] != "a" || second["key"] != "b" {
		t.Fatalf("commit: %v, %v, %v", err, first, second)
	}
	canceled, cancel := context.WithCancel(t.Context())
	err = shared.WithinTx(canceled, func(ctx context.Context) error {
		if err := put(ctx, first, "changed"); err != nil {
			return err
		}
		cancel()
		return nil
	})
	if !errors.Is(err, context.Canceled) || first["key"] != "a" {
		t.Fatalf("cancellation rollback: %v, %v", err, first)
	}
}

func TestWithinTxRejectsNestedWrongStoreAndEscapedContext(t *testing.T) {
	shared, other := NewStore(), NewStore()
	var escaped context.Context
	err := shared.WithinTx(t.Context(), func(ctx context.Context) error {
		escaped = ctx
		if err := shared.WithinTx(ctx, func(context.Context) error { return nil }); !errors.Is(err, ErrNestedTx) {
			t.Fatalf("nested: %v", err)
		}
		if err := other.Write(ctx, func(*Tx) error { return nil }); !errors.Is(err, ErrWrongStore) {
			t.Fatalf("wrong store: %v", err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := shared.Write(escaped, func(*Tx) error { return nil }); !errors.Is(err, ErrTxClosed) {
		t.Fatalf("escaped: %v", err)
	}
}

func TestWithinTxIsolatesReaders(t *testing.T) {
	shared := NewStore()
	records := map[string]string{}
	written, release := make(chan struct{}), make(chan struct{})
	finished := make(chan error, 1)
	go func() {
		finished <- shared.WithinTx(context.Background(), func(ctx context.Context) error {
			if err := shared.Write(ctx, func(tx *Tx) error {
				records["key"] = "value"
				tx.Undo(func() { delete(records, "key") })
				return nil
			}); err != nil {
				return err
			}
			close(written)
			<-release
			return nil
		})
	}()
	<-written
	readStarted := make(chan struct{})
	readResult := make(chan string, 1)
	go func() {
		close(readStarted)
		var value string
		_ = shared.Read(context.Background(), func() error { value = records["key"]; return nil })
		readResult <- value
	}()
	<-readStarted
	select {
	case value := <-readResult:
		t.Fatalf("read before commit: %q", value)
	case <-time.After(20 * time.Millisecond):
	}
	close(release)
	if err := <-finished; err != nil {
		t.Fatal(err)
	}
	if value := <-readResult; value != "value" {
		t.Fatalf("read after commit: %q", value)
	}
}

func TestWithinTxRollbackOnPanic(t *testing.T) {
	shared := NewStore()
	records := map[string]string{}
	func() {
		defer func() { _ = recover() }()
		_ = shared.Write(t.Context(), func(tx *Tx) error {
			records["key"] = "value"
			tx.Undo(func() { delete(records, "key") })
			panic("abort")
		})
	}()
	if len(records) != 0 {
		t.Fatal("write survived panic")
	}
}

func TestConcurrentWrites(t *testing.T) {
	shared := NewStore()
	records := map[int]bool{}
	var group sync.WaitGroup
	for i := range 20 {
		group.Add(1)
		go func() {
			defer group.Done()
			if err := shared.Write(context.Background(), func(tx *Tx) error {
				records[i] = true
				tx.Undo(func() { delete(records, i) })
				return nil
			}); err != nil {
				t.Errorf("write %d: %v", i, err)
			}
		}()
	}
	group.Wait()
	if len(records) != 20 {
		t.Fatalf("writes: %d", len(records))
	}
}
