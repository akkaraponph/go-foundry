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
	CreateJournalEntry(context.Context, domain.Entry) error
	GetJournalEntryByID(context.Context, string) (domain.Entry, error)
	ListJournalEntries(ctx context.Context, page, pageSize int) ([]domain.Entry, error)
	UpdateJournalEntry(context.Context, domain.Entry) error
	DeleteJournalEntry(context.Context, string) error
}

// EntryInput contains the complete editable fields for a journal entry.
type EntryInput struct {
	Title string
	Body  string
}

// EntryService is the inbound port for journal entry use cases.
type EntryService interface {
	CreateJournalEntry(context.Context, EntryInput) mo.Result[domain.Entry]
	GetJournalEntryByID(context.Context, string) mo.Result[domain.Entry]
	ListJournalEntries(ctx context.Context, page, pageSize int) mo.Result[[]domain.Entry]
	UpdateJournalEntry(context.Context, string, EntryInput) mo.Result[domain.Entry]
	DeleteJournalEntry(context.Context, string) mo.Result[struct{}]
}
