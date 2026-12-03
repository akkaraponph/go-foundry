package memory

import (
	"golang-hexagonal-base/internal/adapters/repositories"
	"golang-hexagonal-base/internal/core/ports"
)

type Repository = repositories.UserRepository

func NewRepository() ports.UserRepository {
	return repositories.NewUserRepository()
}
