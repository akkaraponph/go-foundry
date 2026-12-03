package ports

import (
	"context"

	"golang-hexagonal-base/internal/modules/core/domain"
	apperrors "golang-hexagonal-base/internal/shared/errors"

	"github.com/samber/mo"
)

var (
	ErrUserNotFound = apperrors.NotFound("user.not_found", "user not found")
	ErrEmailTaken   = apperrors.Conflict("user.email_taken", "email already exists")
)

// UserRepository is a secondary (outbound) port consumed by the use cases.
type UserRepository interface {
	CreateUser(context.Context, domain.User) error
	GetUserByID(context.Context, string) (domain.User, error)
	ListUsers(context.Context, int, int) ([]domain.User, error)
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
	CreateUser(context.Context, CreateUserInput) mo.Result[domain.User]
	GetUserByID(context.Context, string) mo.Result[domain.User]
	ListUsers(context.Context, int, int) mo.Result[[]domain.User]
}
