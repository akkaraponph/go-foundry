package domain

import (
	"time"

	"golang-hexagonal-base/internal/core/domain"
)

var (
	ErrInvalidUser = domain.ErrInvalidUser
	ErrInvalidID   = domain.ErrInvalidUserID
)

type User = domain.User

func NewUser(id, name, email string, createdAt time.Time) (User, error) {
	return domain.NewUser(id, name, email, createdAt)
}
