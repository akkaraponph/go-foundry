package store

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	apperrors "golang-hexagonal-base/internal/shared/errors"
)

var fastRetry = RetryPolicy{MaxAttempts: 3, BaseDelay: time.Millisecond, MaxDelay: 2 * time.Millisecond}

func TestRetryRetriesTransientTransactionFailures(t *testing.T) {
	for name, transient := range map[string]error{
		"classified":    apperrors.ErrRepositoryRetryTransaction.Wrap(errors.New("cause")),
		"wrapped":       fmt.Errorf("update: %w", apperrors.ErrRepositoryRetryTransaction),
		"deadlock":      postgresError("40P01"),
		"serialization": postgresError("40001"),
	} {
		t.Run(name, func(t *testing.T) {
			calls := 0
			err := RetryWith(t.Context(), fastRetry, func(context.Context) error {
				calls++
				if calls < 3 {
					return transient
				}
				return nil
			})
			if err != nil || calls != 3 {
				t.Fatalf("err = %v, calls = %d, want nil and 3", err, calls)
			}
		})
	}
}

func TestRetryGivesUpAfterMaxAttemptsWithLastError(t *testing.T) {
	calls := 0
	err := RetryWith(t.Context(), fastRetry, func(context.Context) error {
		calls++
		return postgresError("40P01")
	})
	if calls != 3 || err == nil || !isRetryable(err) {
		t.Fatalf("err = %v, calls = %d, want the last retryable error after 3 calls", err, calls)
	}
}

func TestRetryDoesNotRetryOtherErrors(t *testing.T) {
	for name, failure := range map[string]error{
		"duplicate":   apperrors.ErrRepositoryDuplicate,
		"unavailable": postgresError("08006"),
		"plain":       errors.New("boom"),
	} {
		t.Run(name, func(t *testing.T) {
			calls := 0
			err := RetryWith(t.Context(), fastRetry, func(context.Context) error {
				calls++
				return failure
			})
			if calls != 1 || err == nil {
				t.Fatalf("err = %v, calls = %d, want one call and an error", err, calls)
			}
		})
	}
}

func TestRetryStopsWaitingWhenContextIsDone(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	calls := 0
	slow := RetryPolicy{MaxAttempts: 5, BaseDelay: time.Hour, MaxDelay: time.Hour}
	start := time.Now()
	err := RetryWith(ctx, slow, func(context.Context) error {
		calls++
		cancel()
		return postgresError("40001")
	})
	if !errors.Is(err, context.Canceled) || calls != 1 || time.Since(start) > time.Second {
		t.Fatalf("err = %v, calls = %d, want context.Canceled after one call", err, calls)
	}
}

func TestRetryRefusesCanceledContextMissingCallbackAndOpenTransaction(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	called := false
	if err := Retry(ctx, func(context.Context) error { called = true; return nil }); !errors.Is(err, context.Canceled) || called {
		t.Fatalf("canceled: err = %v, called = %v", err, called)
	}
	if err := Retry(t.Context(), nil); err == nil {
		t.Fatal("nil callback accepted")
	}
	inTx := context.WithValue(t.Context(), controlTxKey{}, &controlTxState{active: true})
	if err := Retry(inTx, func(context.Context) error { called = true; return nil }); !errors.Is(err, ErrNestedTransaction) || called {
		t.Fatalf("inside transaction: err = %v, called = %v", err, called)
	}
}

func TestRetryNormalizesZeroPolicy(t *testing.T) {
	calls := 0
	err := RetryWith(t.Context(), RetryPolicy{}, func(context.Context) error {
		calls++
		return postgresError("40001")
	})
	if calls != DefaultRetryPolicy.MaxAttempts || err == nil {
		t.Fatalf("err = %v, calls = %d, want %d calls", err, calls, DefaultRetryPolicy.MaxAttempts)
	}
}
