package postgres

import (
	"go-foundry/internal/modules/todo/ports"
	"go-foundry/internal/platform/database/store"
)

var (
	_ *TodoRepository                                    = (*TodoRepositoryImpl)(nil)
	_ func(*store.UnitOfWork) ports.TenantTodoRepository = NewRepository
)
