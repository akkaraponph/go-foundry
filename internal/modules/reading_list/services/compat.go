package services

import (
	"go-foundry/internal/modules/reading_list/ports"
	"go-foundry/internal/platform/database/store"
)

// TenantService is the previous name of ReadingListService.
//
// Deprecated: use ReadingListService.
type TenantService = ReadingListService

// NewTenantService constructs a ReadingListService.
//
// Deprecated: use NewReadingListService.
func NewTenantService(auth ports.Authorizer, uow *store.UnitOfWork, repo ports.TenantItemRepository) ports.TenantItemService {
	return NewReadingListService(auth, uow, repo)
}
