package application

import (
	"golang-hexagonal-base/internal/core/ports"
	"golang-hexagonal-base/internal/core/services"
	"golang-hexagonal-base/internal/shared/pagination"
)

const (
	DefaultPageSize = pagination.DefaultPageSize
	MaxPageSize     = pagination.MaxPageSize
)

type Service = services.UserService

func NewService(repo UserRepository) UserService {
	return services.NewUserService(repo)
}

func NewServiceWithPublisher(repo UserRepository, events ports.UserCreatedPublisher) UserService {
	return services.NewUserServiceWithPublisher(repo, events)
}
