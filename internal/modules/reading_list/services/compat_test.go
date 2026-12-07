package services

import (
	"go-foundry/internal/modules/reading_list/ports"
	"go-foundry/internal/platform/database/store"
)

var (
	_ *ReadingListService                                                                           = (*TenantService)(nil)
	_ func(ports.Authorizer, *store.UnitOfWork, ports.TenantItemRepository) ports.TenantItemService = NewTenantService
)
