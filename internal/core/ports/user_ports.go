package ports

import (
	"context"

	"golang-hexagonal-base/internal/core/domain"
	apperrors "golang-hexagonal-base/internal/shared/errors"

	"github.com/samber/mo"
)

var (
	ErrUserNotFound = apperrors.NotFound("user.not_found", "user not found")
	ErrEmailTaken   = apperrors.Conflict("user.email_taken", "email already exists")
)

// UserRepository is a secondary (outbound) port consumed by the use cases.
type UserRepository interface {
	Create(context.Context, domain.User) error
	GetByID(context.Context, string) (domain.User, error)
	List(context.Context, int, int) ([]domain.User, error)
}

// UserCreatedPublisher announces a completed user creation.
type UserCreatedPublisher interface {
	PublishUserCreated(context.Context, string) error
}

// CreateUserInput is the inbound request to create a user.
type CreateUserInput struct {
	Name  string
	Email string
}

// UserService is the primary (inbound) port exposed to delivery adapters.
type UserService interface {
	Create(context.Context, CreateUserInput) mo.Result[domain.User]
	GetByID(context.Context, string) mo.Result[domain.User]
	List(context.Context, int, int) mo.Result[[]domain.User]
}
