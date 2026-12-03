package transaction_test

import (
	"context"
	"errors"
	"testing"

	"golang-hexagonal-base/internal/shared/transaction"
)

type fakeRunner struct{ calls int }

func (f *fakeRunner) WithinTx(ctx context.Context, fn func(context.Context) error) error {
	f.calls++
	return fn(ctx)
}

func (f *fakeRunner) WithinTenant(ctx context.Context, _ string, fn func(context.Context) error) error {
	f.calls++
	return fn(ctx)
}

type ctxKey struct{}

func TestDoReturnsValueAndPassesTransactionContext(t *testing.T) {
	r := &fakeRunner{}
	ctx := context.WithValue(context.Background(), ctxKey{}, "scoped")
	got, err := transaction.Do(ctx, r, func(txCtx context.Context) (string, error) {
		return txCtx.Value(ctxKey{}).(string), nil
	})
	if err != nil || got != "scoped" || r.calls != 1 {
		t.Fatalf("Do = %q, %v, calls %d", got, err, r.calls)
	}
}

func TestDoReturnsZeroValueOnError(t *testing.T) {
	want := errors.New("boom")
	got, err := transaction.Do(context.Background(), &fakeRunner{}, func(context.Context) (int, error) {
		return 42, want // a value returned with an error must not escape
	})
	if !errors.Is(err, want) || got != 0 {
		t.Fatalf("Do = %d, %v, want 0 and %v", got, err, want)
	}
}

func TestDoTenantPassesAccess(t *testing.T) {
	r := &fakeRunner{}
	got, err := transaction.DoTenant(context.Background(), r, "tenant-a", func(context.Context) ([]int, error) {
		return []int{1, 2}, nil
	})
	if err != nil || len(got) != 2 || r.calls != 1 {
		t.Fatalf("DoTenant = %v, %v, calls %d", got, err, r.calls)
	}
	want := errors.New("boom")
	if got, err := transaction.DoTenant(context.Background(), r, "tenant-a", func(context.Context) ([]int, error) {
		return []int{1}, want
	}); !errors.Is(err, want) || got != nil {
		t.Fatalf("DoTenant error = %v, %v", got, err)
	}
}
