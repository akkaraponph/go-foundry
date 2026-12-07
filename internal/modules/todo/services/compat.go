package services

import (
	"go-foundry/internal/modules/todo/ports"
	"go-foundry/internal/platform/database/store"
)

// TenantService is the previous name of TodoService.
//
// Deprecated: use TodoService.
type TenantService = TodoService

// NewTenantService constructs a TodoService.
//
// Deprecated: use NewTodoService.
func NewTenantService(auth ports.Authorizer, uow *store.UnitOfWork, repo ports.TenantTodoRepository) ports.TenantTodoService {
	return NewTodoService(auth, uow, repo)
}
