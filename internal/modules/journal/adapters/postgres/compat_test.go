package postgres

import (
	"go-foundry/internal/modules/journal/ports"
	"go-foundry/internal/platform/database/store"
)

var (
	_ *JournalEntryRepository                             = (*Repository)(nil)
	_ func(*store.UnitOfWork) ports.TenantEntryRepository = NewRepository
)
