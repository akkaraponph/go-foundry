package ports

import (
	"context"

	coredomain "golang-hexagonal-base/internal/modules/core/domain"
	tenant "golang-hexagonal-base/internal/modules/tenant/domain"
)

// TenantTodoRepository persists workspace-scoped todos in PostgreSQL.
type TenantTodoRepository interface {
	CreateTodo(ctx context.Context, tenantID tenant.TenantID, todo coredomain.Todo) error
	GetTodoByID(ctx context.Context, tenantID tenant.TenantID, id string) (coredomain.Todo, error)
	ListTodos(ctx context.Context, tenantID tenant.TenantID, page, pageSize int) ([]coredomain.Todo, error)
	CountTodos(ctx context.Context, tenantID tenant.TenantID) (int, error)
	UpdateTodo(ctx context.Context, tenantID tenant.TenantID, todo coredomain.Todo) error
	DeleteTodo(ctx context.Context, tenantID tenant.TenantID, id string) error
}
