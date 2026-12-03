package ports

import (
	"context"

	coreports "go-foundry/internal/modules/core/ports"
	"go-foundry/internal/modules/reading_list/domain"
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

// Authorizer is the shared workspace authorization contract.
type Authorizer = coreports.WorkspaceAuthorizer
