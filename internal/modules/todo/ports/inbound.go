package ports

import (
	"context"

	coredomain "go-foundry/internal/modules/core/domain"
	coreports "go-foundry/internal/modules/core/ports"

	"github.com/samber/mo"
)

// Authorizer is the shared workspace authorization contract.
type Authorizer = coreports.WorkspaceAuthorizer

// TenantTodoService exposes workspace-isolated todo use cases.
type TenantTodoService interface {
	Create(ctx context.Context, actor coreports.UserID, tenantID coreports.TenantID, input TodoInput) mo.Result[coredomain.Todo]
	GetByID(ctx context.Context, actor coreports.UserID, tenantID coreports.TenantID, id string) mo.Result[coredomain.Todo]
	List(ctx context.Context, actor coreports.UserID, tenantID coreports.TenantID, page, pageSize int) mo.Result[TodoPage]
	ListFiltered(ctx context.Context, actor coreports.UserID, tenantID coreports.TenantID, filter TodoFilter, page, pageSize int) mo.Result[TodoPage]
	Update(ctx context.Context, actor coreports.UserID, tenantID coreports.TenantID, id string, input TodoInput) mo.Result[coredomain.Todo]
	Delete(ctx context.Context, actor coreports.UserID, tenantID coreports.TenantID, id string) mo.Result[struct{}]
}
