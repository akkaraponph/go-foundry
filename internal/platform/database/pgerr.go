package database

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5/pgconn"
	apperrors "golang-hexagonal-base/internal/shared/errors"
	"gorm.io/gorm"
)

// ClassifyError maps PostgreSQL SQLSTATE codes and GORM sentinels to
// transport-independent repository errors while preserving context errors.
func ClassifyError(ctx context.Context, err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	if ctx != nil && ctx.Err() != nil {
		return ctx.Err()
	}
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return apperrors.ErrRepositoryNotFound.Wrap(err)
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		switch pgErr.Code {
		case "23505":
			return apperrors.ErrRepositoryDuplicate.Wrap(err)
		case "23503":
			return apperrors.ErrRepositoryReference.Wrap(err)
		case "23514":
			return apperrors.ErrRepositoryConstraint.Wrap(err)
		case "42501":
			return apperrors.PermissionDenied("repository.rls_denied", "tenant scope rejected the operation").Wrap(err)
		case "40001", "40P01", "55P03":
			return apperrors.ErrRepositoryRetryTransaction.Wrap(err)
		case "57014":
			return apperrors.ErrRepositoryUnavailable.Wrap(err)
		}
	}
	return apperrors.ErrRepositoryInternal.Wrap(err)
}
