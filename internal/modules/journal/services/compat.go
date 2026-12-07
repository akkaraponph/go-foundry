package services

import (
	"go-foundry/internal/modules/journal/ports"
	"go-foundry/internal/platform/database/store"
)

// TenantService is the previous name of JournalService.
//
// Deprecated: use JournalService.
type TenantService = JournalService

// NewTenantService constructs a JournalService.
//
// Deprecated: use NewJournalService.
func NewTenantService(auth ports.Authorizer, uow *store.UnitOfWork, repo ports.TenantEntryRepository) ports.TenantEntryService {
	return NewJournalService(auth, uow, repo)
}
