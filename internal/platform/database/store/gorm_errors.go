package store

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"strings"

	apperrors "go-foundry/internal/shared/errors"

	"gorm.io/gorm"
)

// WrapGORMError converts a GORM or PostgreSQL error into a shared repository
// error while retaining its cause. It passes through nil, context errors,
// and errors already classified by the application.
//
// Call this on the error returned by a repository operation. Check RowsAffected
// separately when a successful update or delete must affect an existing row.
func WrapGORMError(err error) error {
	if err == nil || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	if _, ok := apperrors.AsError(err); ok {
		return err
	}

	switch {
	case errors.Is(err, gorm.ErrRecordNotFound), errors.Is(err, sql.ErrNoRows):
		return apperrors.ErrRepositoryNotFound.Wrap(err)
	case errors.Is(err, gorm.ErrDuplicatedKey):
		return apperrors.ErrRepositoryDuplicate.Wrap(err)
	case errors.Is(err, gorm.ErrForeignKeyViolated):
		return apperrors.ErrRepositoryReference.Wrap(err)
	case errors.Is(err, gorm.ErrCheckConstraintViolated):
		return apperrors.ErrRepositoryConstraint.Wrap(err)
	case errors.Is(err, driver.ErrBadConn), errors.Is(err, sql.ErrConnDone):
		return apperrors.ErrRepositoryUnavailable.Wrap(err)
	}

	if pgErr, ok := errors.AsType[interface {
		error
		SQLState() string
	}](err); ok {
		state := pgErr.SQLState()
		switch state {
		case "23505": // unique_violation
			return apperrors.ErrRepositoryDuplicate.Wrap(err)
		case "23503": // foreign_key_violation
			return apperrors.ErrRepositoryReference.Wrap(err)
		case "23502", "23514": // not_null_violation, check_violation
			return apperrors.ErrRepositoryConstraint.Wrap(err)
		case "40001", "40P01": // serialization_failure, deadlock_detected
			return apperrors.ErrRepositoryRetryTransaction.Wrap(err)
		case "55P03", "57014", "53300", "57P01", "57P02", "57P03": // lock/query unavailable, connection limit or shutdown
			return apperrors.ErrRepositoryUnavailable.Wrap(err)
		}
		if strings.HasPrefix(state, "08") { // connection exception
			return apperrors.ErrRepositoryUnavailable.Wrap(err)
		}
	}

	return apperrors.ErrRepositoryInternal.Wrap(err)
}
