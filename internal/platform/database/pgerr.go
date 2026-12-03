package database

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"strings"

	apperrors "go-foundry/internal/shared/errors"

	"github.com/jackc/pgx/v5/pgconn"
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
	if _, ok := apperrors.AsError(err); ok {
		return err
	}
	if errors.Is(err, driver.ErrBadConn) || errors.Is(err, sql.ErrConnDone) {
		return apperrors.ErrRepositoryUnavailable.Wrap(err)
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
		case "40001", "40P01":
			return apperrors.ErrRepositoryRetryTransaction.Wrap(err)
		case "55P03", "57014", "53300", "57P01", "57P02", "57P03":
			return apperrors.ErrRepositoryUnavailable.Wrap(err)
		}
		if strings.HasPrefix(pgErr.Code, "08") {
			return apperrors.ErrRepositoryUnavailable.Wrap(err)
		}
	}
	return apperrors.ErrRepositoryInternal.Wrap(err)
}
