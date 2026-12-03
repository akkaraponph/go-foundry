package ports

import (
	"context"

	"go-foundry/internal/modules/core/domain"
	"go-foundry/internal/modules/core/domain/events"
	apperrors "go-foundry/internal/shared/errors"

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

// UserCreatedOutboxRepository stores the durable event inside the caller's
// user-creation transaction.
type UserCreatedOutboxRepository interface {
	CreateUserCreatedOutbox(context.Context, events.UserCreatedOutbox) error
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
