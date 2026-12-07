package postgres

import (
	"go-foundry/internal/modules/journal/ports"
	"go-foundry/internal/platform/database/store"
)

// Repository is the previous name of JournalEntryRepository.
//
// Deprecated: use JournalEntryRepository.
type Repository = JournalEntryRepository

// NewRepository constructs a JournalEntryRepository.
//
// Deprecated: use NewJournalEntryRepository.
func NewRepository(uow *store.UnitOfWork) ports.TenantEntryRepository {
	return NewJournalEntryRepository(uow)
}
