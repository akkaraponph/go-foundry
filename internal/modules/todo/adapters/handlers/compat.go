package handlers

import (
	"go-foundry/internal/modules/todo/ports"
)

// Handler is the previous name of TodoHandler.
//
// Deprecated: use TodoHandler.
type Handler = TodoHandler

// NewHandler constructs a TodoHandler.
//
// Deprecated: use NewTodoHandler.
func NewHandler(auth ports.Authorizer, todos ports.TenantTodoService) *Handler {
	return NewTodoHandler(auth, todos)
}
