package store

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"testing"

	apperrors "go-foundry/internal/shared/errors"

	"gorm.io/gorm"
)

type postgresError string

func (postgresError) Error() string      { return "private PostgreSQL diagnostic" }
func (e postgresError) SQLState() string { return string(e) }

func TestWrapGORMErrorClassifiesAndPreservesCause(t *testing.T) {
	tests := []struct {
		name  string
		cause error
		want  *apperrors.Error
	}{
		{"GORM missing row", gorm.ErrRecordNotFound, apperrors.ErrRepositoryNotFound},
		{"SQL missing row", sql.ErrNoRows, apperrors.ErrRepositoryNotFound},
		{"GORM duplicate", gorm.ErrDuplicatedKey, apperrors.ErrRepositoryDuplicate},
		{"PostgreSQL duplicate", postgresError("23505"), apperrors.ErrRepositoryDuplicate},
		{"GORM foreign key", gorm.ErrForeignKeyViolated, apperrors.ErrRepositoryReference},
		{"PostgreSQL foreign key", postgresError("23503"), apperrors.ErrRepositoryReference},
		{"GORM check", gorm.ErrCheckConstraintViolated, apperrors.ErrRepositoryConstraint},
		{"PostgreSQL check", postgresError("23514"), apperrors.ErrRepositoryConstraint},
		{"PostgreSQL not null", postgresError("23502"), apperrors.ErrRepositoryConstraint},
		{"serialization failure", postgresError("40001"), apperrors.ErrRepositoryRetryTransaction},
		{"deadlock", postgresError("40P01"), apperrors.ErrRepositoryRetryTransaction},
		{"lock unavailable", postgresError("55P03"), apperrors.ErrRepositoryUnavailable},
		{"query canceled by server", postgresError("57014"), apperrors.ErrRepositoryUnavailable},
		{"bad connection", driver.ErrBadConn, apperrors.ErrRepositoryUnavailable},
		{"closed connection", sql.ErrConnDone, apperrors.ErrRepositoryUnavailable},
		{"connection exception", postgresError("08006"), apperrors.ErrRepositoryUnavailable},
		{"unknown transaction outcome", postgresError("08007"), apperrors.ErrRepositoryUnavailable},
		{"connection limit", postgresError("53300"), apperrors.ErrRepositoryUnavailable},
		{"starting up", postgresError("57P03"), apperrors.ErrRepositoryUnavailable},
		{"unknown SQLSTATE", postgresError("42601"), apperrors.ErrRepositoryInternal},
		{"unknown error", errors.New("private diagnostic"), apperrors.ErrRepositoryInternal},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cause := fmt.Errorf("write record: %w", tt.cause)
			got := WrapGORMError(cause)
			if !errors.Is(got, tt.want) {
				t.Fatalf("got %v, want classification %s", got, tt.want.Code)
			}
			if errors.Unwrap(got) != cause || !errors.Is(got, tt.cause) {
				t.Fatalf("original cause was lost: %v", got)
			}
			const fallback = "something went wrong"
			wantMessage := tt.want.Message
			if tt.want.Kind == apperrors.KindInternal {
				wantMessage = fallback
			}
			if message := apperrors.PublicMessage(got, fallback); message != wantMessage {
				t.Fatalf("public message = %q, want %q", message, wantMessage)
			}
		})
	}
}

func TestWrapGORMErrorPassesThroughClassifiedErrors(t *testing.T) {
	classified := apperrors.Conflict("user.email_taken", "email already exists")
	for _, err := range []error{
		nil,
		fmt.Errorf("get record: %w", context.Canceled),
		context.DeadlineExceeded,
		classified.Wrap(gorm.ErrDuplicatedKey),
		WrapGORMError(gorm.ErrRecordNotFound),
	} {
		if got := WrapGORMError(err); got != err {
			t.Errorf("got %v, want original error %v", got, err)
		}
	}
}
