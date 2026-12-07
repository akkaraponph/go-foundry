package repository

import (
	"go-foundry/internal/modules/tenant/ports"
	"go-foundry/internal/platform/database/store"
)

// TenantRepositoryImpl is the previous name of WorkspaceRepository.
//
// Deprecated: use WorkspaceRepository.
type TenantRepositoryImpl = WorkspaceRepository

// NewRepository constructs a WorkspaceRepository.
//
// Deprecated: use NewWorkspaceRepository.
func NewRepository(uow *store.UnitOfWork) ports.TenantRepository {
	return NewWorkspaceRepository(uow)
}
