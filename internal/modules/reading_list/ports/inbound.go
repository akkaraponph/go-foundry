package ports

import (
	"context"

	"github.com/samber/mo"
	"golang-hexagonal-base/internal/modules/reading_list/domain"
)

// TenantItemService is the inbound port for tenant-scoped reading list item use cases.
type TenantItemService interface {
	Create(ctx context.Context, actor UserID, tenantID TenantID, input ItemInput) mo.Result[domain.Item]
	GetByID(ctx context.Context, actor UserID, tenantID TenantID, id string) mo.Result[domain.Item]
	List(ctx context.Context, actor UserID, tenantID TenantID, page, pageSize int) mo.Result[ItemPage]
	Update(ctx context.Context, actor UserID, tenantID TenantID, id string, input ItemInput) mo.Result[domain.Item]
	Delete(ctx context.Context, actor UserID, tenantID TenantID, id string) mo.Result[struct{}]
}
