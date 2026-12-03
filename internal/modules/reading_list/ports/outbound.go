package ports

import (
	"context"

	"golang-hexagonal-base/internal/modules/reading_list/domain"
)

// ItemRepository is the outbound port for reading list item storage.
type ItemRepository interface {
	CreateReadingListItem(context.Context, domain.Item) error
	GetReadingListItemByID(context.Context, string) (domain.Item, error)
	ListReadingListItems(ctx context.Context, page, pageSize int) ([]domain.Item, error)
	UpdateReadingListItem(context.Context, domain.Item) error
	DeleteReadingListItem(context.Context, string) error
}

// TenantItemRepository is the tenant-scoped persistence port for reading list items.
// It follows the specification's GetByID(ctx, tenantID, id) pattern across all CRUD and count methods.
type TenantItemRepository interface {
	Create(ctx context.Context, tenantID TenantID, item domain.Item) error
	GetByID(ctx context.Context, tenantID TenantID, id string) (domain.Item, error)
	List(ctx context.Context, tenantID TenantID, page, pageSize int) ([]domain.Item, error)
	Count(ctx context.Context, tenantID TenantID) (int, error)
	Update(ctx context.Context, tenantID TenantID, item domain.Item) error
	Delete(ctx context.Context, tenantID TenantID, id string) error
}

// Authorizer verifies tenant membership and permission before resource access.
type Authorizer interface {
	Require(ctx context.Context, actor UserID, tenantID TenantID, permission Permission) (Access, error)
}

// TenantUnitOfWork runs a callback inside a PostgreSQL transaction scoped to access.
type TenantUnitOfWork interface {
	WithinTenant(ctx context.Context, access Access, fn func(context.Context) error) error
}
