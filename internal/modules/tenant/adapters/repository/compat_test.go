package repository

import (
	"go-foundry/internal/modules/tenant/ports"
	"go-foundry/internal/platform/database/store"
)

var (
	_ *WorkspaceRepository                           = (*TenantRepositoryImpl)(nil)
	_ func(*store.UnitOfWork) ports.TenantRepository = NewRepository
)
