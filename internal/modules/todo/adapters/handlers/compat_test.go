package handlers

import "go-foundry/internal/modules/todo/ports"

var (
	_ *TodoHandler                                             = (*Handler)(nil)
	_ func(ports.Authorizer, ports.TenantTodoService) *Handler = NewHandler
)
