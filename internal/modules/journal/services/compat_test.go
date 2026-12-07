package services

import (
	"go-foundry/internal/modules/journal/ports"
	"go-foundry/internal/platform/database/store"
)

var (
	_ *JournalService                                                                                 = (*TenantService)(nil)
	_ func(ports.Authorizer, *store.UnitOfWork, ports.TenantEntryRepository) ports.TenantEntryService = NewTenantService
)
