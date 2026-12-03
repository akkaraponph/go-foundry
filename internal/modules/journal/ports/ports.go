package ports

import (
	"context"
	"errors"

	"golang-hexagonal-base/internal/modules/journal/domain"

	"github.com/samber/mo"
)

var ErrEntryNotFound = errors.New("journal entry not found")

// EntryRepository is the outbound port for journal entry storage.
type EntryRepository interface {
	Create(context.Context, domain.Entry) error
	GetByID(context.Context, string) (domain.Entry, error)
	List(ctx context.Context, page, pageSize int) ([]domain.Entry, error)
	Update(context.Context, domain.Entry) error
	Delete(context.Context, string) error
}

// EntryInput contains the complete editable fields for a journal entry.
type EntryInput struct {
	Title string
	Body  string
}

// EntryService is the inbound port for journal entry use cases.
type EntryService interface {
	Create(context.Context, EntryInput) mo.Result[domain.Entry]
	GetByID(context.Context, string) mo.Result[domain.Entry]
	List(ctx context.Context, page, pageSize int) mo.Result[[]domain.Entry]
	Update(context.Context, string, EntryInput) mo.Result[domain.Entry]
	Delete(context.Context, string) mo.Result[struct{}]
}
