package postgres

import (
	"go-foundry/internal/modules/todo/ports"
	"go-foundry/internal/platform/database/store"
)

// TodoRepositoryImpl is the previous name of TodoRepository.
//
// Deprecated: use TodoRepository.
type TodoRepositoryImpl = TodoRepository

// NewRepository constructs a TodoRepository.
//
// Deprecated: use NewTodoRepository.
func NewRepository(uow *store.UnitOfWork) ports.TenantTodoRepository {
	return NewTodoRepository(uow)
}
