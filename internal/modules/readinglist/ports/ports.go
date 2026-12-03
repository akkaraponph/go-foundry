package ports

import (
	"context"

	"golang-hexagonal-base/internal/modules/readinglist/domain"

	"github.com/samber/mo"
)

// ItemRepository is the outbound port for reading list item storage.
type ItemRepository interface {
	Create(context.Context, domain.Item) error
	GetByID(context.Context, string) (domain.Item, error)
	List(ctx context.Context, page, pageSize int) ([]domain.Item, error)
	Update(context.Context, domain.Item) error
	Delete(context.Context, string) error
}

// ItemInput contains the complete editable fields for a reading list item.
type ItemInput struct {
	Title string
	URL   string
	Read  bool
}

// ItemService is the inbound port for reading list item use cases.
type ItemService interface {
	Create(context.Context, ItemInput) mo.Result[domain.Item]
	GetByID(context.Context, string) mo.Result[domain.Item]
	List(ctx context.Context, page, pageSize int) mo.Result[[]domain.Item]
	Update(context.Context, string, ItemInput) mo.Result[domain.Item]
	Delete(context.Context, string) mo.Result[struct{}]
}
