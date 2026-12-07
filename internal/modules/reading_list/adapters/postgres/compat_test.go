package postgres

import (
	"go-foundry/internal/modules/reading_list/ports"
	"go-foundry/internal/platform/database/store"
)

var (
	_ *ReadingListRepository                             = (*Repository)(nil)
	_ func(*store.UnitOfWork) ports.TenantItemRepository = NewRepository
)
