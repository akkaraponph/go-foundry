package services

import (
	"log/slog"

	"go-foundry/internal/modules/tenant/ports"
	"go-foundry/internal/platform/database/store"
)

var (
	_ *WorkspaceApplicationService                                                            = (*Service)(nil)
	_ func(ports.TenantRepository, *store.UnitOfWork, ...*slog.Logger) ports.WorkspaceService = NewTenantService
)
