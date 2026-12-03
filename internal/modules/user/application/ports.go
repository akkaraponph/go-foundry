package application

import "golang-hexagonal-base/internal/core/ports"

var (
	ErrUserNotFound = ports.ErrUserNotFound
	ErrEmailTaken   = ports.ErrEmailTaken
)

type (
	UserRepository  = ports.UserRepository
	CreateUserInput = ports.CreateUserInput
	UserService     = ports.UserService
)
