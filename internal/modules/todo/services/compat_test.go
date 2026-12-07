package services

import (
	"go-foundry/internal/modules/todo/ports"
	"go-foundry/internal/platform/database/store"
)

var (
	_ *TodoService                                                                                  = (*TenantService)(nil)
	_ func(ports.Authorizer, *store.UnitOfWork, ports.TenantTodoRepository) ports.TenantTodoService = NewTenantService
)
