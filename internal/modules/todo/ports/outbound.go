package ports

import (
	"context"

	coredomain "golang-hexagonal-base/internal/modules/core/domain"
	tenant "golang-hexagonal-base/internal/modules/tenant/domain"
)

// TenantUnitOfWork runs a callback inside a PostgreSQL transaction bound to access.
type TenantUnitOfWork interface {
	WithinTenant(ctx context.Context, access tenant.Access, fn func(context.Context) error) error
}

// TenantTodoRepository persists workspace-scoped todos in PostgreSQL.
type TenantTodoRepository interface {
	Create(ctx context.Context, tenantID tenant.TenantID, todo coredomain.Todo) error
	GetByID(ctx context.Context, tenantID tenant.TenantID, id string) (coredomain.Todo, error)
	List(ctx context.Context, tenantID tenant.TenantID, page, pageSize int) ([]coredomain.Todo, error)
	Count(ctx context.Context, tenantID tenant.TenantID) (int, error)
	Update(ctx context.Context, tenantID tenant.TenantID, todo coredomain.Todo) error
	Delete(ctx context.Context, tenantID tenant.TenantID, id string) error
}
