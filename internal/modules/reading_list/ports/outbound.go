package ports

import (
	"context"

	"golang-hexagonal-base/internal/modules/reading_list/domain"
)

// TenantItemRepository is the tenant-scoped persistence port for reading list items.
// Every method takes the tenant ID explicitly and names its resource.
type TenantItemRepository interface {
	CreateReadingListItem(ctx context.Context, tenantID TenantID, item domain.Item) error
	GetReadingListItemByID(ctx context.Context, tenantID TenantID, id string) (domain.Item, error)
	ListReadingListItems(ctx context.Context, tenantID TenantID, page, pageSize int) ([]domain.Item, error)
	CountReadingListItems(ctx context.Context, tenantID TenantID) (int, error)
	UpdateReadingListItem(ctx context.Context, tenantID TenantID, item domain.Item) error
	DeleteReadingListItem(ctx context.Context, tenantID TenantID, id string) error
}

// Authorizer verifies tenant membership and permission before resource access.
type Authorizer interface {
	Require(ctx context.Context, actor UserID, tenantID TenantID, permission Permission) (Access, error)
}
