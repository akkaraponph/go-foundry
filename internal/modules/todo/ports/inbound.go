package ports

import (
	"context"

	"github.com/samber/mo"
	coredomain "golang-hexagonal-base/internal/modules/core/domain"
	tenant "golang-hexagonal-base/internal/modules/tenant/domain"
)

// Authorizer verifies tenant membership and permission before resource access.
type Authorizer interface {
	Require(ctx context.Context, actor tenant.UserID, tenantID tenant.TenantID, permission tenant.Permission) (tenant.Access, error)
}

// TenantTodoService exposes workspace-isolated todo use cases.
type TenantTodoService interface {
	Create(ctx context.Context, actor tenant.UserID, tenantID tenant.TenantID, input TodoInput) mo.Result[coredomain.Todo]
	GetByID(ctx context.Context, actor tenant.UserID, tenantID tenant.TenantID, id string) mo.Result[coredomain.Todo]
	List(ctx context.Context, actor tenant.UserID, tenantID tenant.TenantID, page, pageSize int) mo.Result[TodoPage]
	Update(ctx context.Context, actor tenant.UserID, tenantID tenant.TenantID, id string, input TodoInput) mo.Result[coredomain.Todo]
	Delete(ctx context.Context, actor tenant.UserID, tenantID tenant.TenantID, id string) mo.Result[struct{}]
}
