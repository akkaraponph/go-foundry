package services

import (
	"log/slog"

	"go-foundry/internal/modules/tenant/ports"
	"go-foundry/internal/platform/database/store"
)

// Service is the previous name of WorkspaceApplicationService.
//
// Deprecated: use WorkspaceApplicationService.
type Service = WorkspaceApplicationService

// NewTenantService constructs a WorkspaceApplicationService.
//
// Deprecated: use NewWorkspaceApplicationService.
func NewTenantService(repo ports.TenantRepository, uow *store.UnitOfWork, logger ...*slog.Logger) ports.WorkspaceService {
	return NewWorkspaceApplicationService(repo, uow, logger...)
}
