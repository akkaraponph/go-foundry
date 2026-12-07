package handlers

import "go-foundry/internal/modules/tenant/ports"

// HandlerDependencies is the previous name of WorkspaceHandler.
//
// Deprecated: use WorkspaceHandler.
type HandlerDependencies = WorkspaceHandler

// NewHandler constructs a WorkspaceHandler.
//
// Deprecated: use NewWorkspaceHandler.
func NewHandler(workspaces ports.WorkspaceService) *HandlerDependencies {
	return NewWorkspaceHandler(workspaces)
}
