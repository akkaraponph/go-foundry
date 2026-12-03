package database

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"testing"

	apperrors "go-foundry/internal/shared/errors"

	"github.com/jackc/pgx/v5/pgconn"
)

func TestClassifyErrorRetryAndAvailabilitySQLStates(t *testing.T) {
	tests := []struct {
		state string
		want  error
	}{
		{"40001", apperrors.ErrRepositoryRetryTransaction},
		{"40P01", apperrors.ErrRepositoryRetryTransaction},
		{"55P03", apperrors.ErrRepositoryUnavailable},
		{"57014", apperrors.ErrRepositoryUnavailable},
		{"53300", apperrors.ErrRepositoryUnavailable},
		{"57P01", apperrors.ErrRepositoryUnavailable},
		{"57P02", apperrors.ErrRepositoryUnavailable},
		{"57P03", apperrors.ErrRepositoryUnavailable},
		{"08006", apperrors.ErrRepositoryUnavailable},
	}
	for _, tt := range tests {
		t.Run(tt.state, func(t *testing.T) {
			cause := &pgconn.PgError{Code: tt.state, Message: "test failure"}
			got := ClassifyError(t.Context(), errors.Join(errors.New("wrapped"), cause))
			if !errors.Is(got, tt.want) {
				t.Fatalf("ClassifyError = %v, want category %v", got, tt.want)
			}
			if !errors.Is(got, cause) {
				t.Fatalf("ClassifyError lost PostgreSQL cause: %v", got)
			}
		})
	}
}

func TestClassifyErrorMapsClosedConnectionsAndPreservesApplicationErrors(t *testing.T) {
	for _, cause := range []error{driver.ErrBadConn, sql.ErrConnDone} {
		got := ClassifyError(t.Context(), cause)
		if !errors.Is(got, apperrors.ErrRepositoryUnavailable) || !errors.Is(got, cause) {
			t.Errorf("ClassifyError(%v) = %v, want unavailable preserving cause", cause, got)
		}
	}

	classified := apperrors.Conflict("resource.conflict", "resource changed")
	if got := ClassifyError(t.Context(), classified); got != classified {
		t.Fatalf("ClassifyError(classified) = %v, want original application error", got)
	}
}

func TestClassifyErrorPreservesCanceledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	got := ClassifyError(ctx, &pgconn.PgError{Code: "57014", Message: "query canceled"})
	if !errors.Is(got, context.Canceled) {
		t.Fatalf("ClassifyError = %v, want context.Canceled", got)
	}
}
