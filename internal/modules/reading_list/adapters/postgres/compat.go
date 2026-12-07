package postgres

import (
	"go-foundry/internal/modules/reading_list/ports"
	"go-foundry/internal/platform/database/store"
)

// Repository is the previous name of ReadingListRepository.
//
// Deprecated: use ReadingListRepository.
type Repository = ReadingListRepository

// NewRepository constructs a ReadingListRepository.
//
// Deprecated: use NewReadingListRepository.
func NewRepository(uow *store.UnitOfWork) ports.TenantItemRepository {
	return NewReadingListRepository(uow)
}
