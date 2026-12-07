package handlers

import "go-foundry/internal/modules/tenant/ports"

var (
	_ *WorkspaceHandler                                 = (*HandlerDependencies)(nil)
	_ func(ports.WorkspaceService) *HandlerDependencies = NewHandler
)
