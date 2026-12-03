package domain

import (
	"strings"
	"time"

	apperrors "golang-hexagonal-base/internal/shared/errors"
)

// User validation errors. Both report "invalid user" to clients.
var (
	ErrInvalidUser   = apperrors.Invalid("user.invalid", "invalid user")
	ErrInvalidUserID = apperrors.Invalid("user.invalid_id", "invalid user")
)

// User is a registered user.
type User struct {
	ID        string
	Name      string
	Email     string
	CreatedAt time.Time
}

// NewUser validates and constructs a user from application input.
func NewUser(id, name, email string, createdAt time.Time) (User, error) {
	id = strings.TrimSpace(id)
	name = strings.TrimSpace(name)
	email = strings.TrimSpace(email)
	if id == "" {
		return User{}, ErrInvalidUserID
	}
	if name == "" || email == "" {
		return User{}, ErrInvalidUser
	}
	return User{ID: id, Name: name, Email: email, CreatedAt: createdAt.UTC()}, nil
}
