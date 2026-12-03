// Package dto holds the HTTP request and response shapes for the todo handlers.
package dto

import (
	"time"

	httputils "go-foundry/internal/adapters/http/utils"
	coredomain "go-foundry/internal/modules/core/domain"
)

// TodoRequest is the body of a workspace-scoped todo create or update.
// Pointer and strict fields let the handler reject omitted or mistyped values.
type TodoRequest struct {
	Title       *string              `json:"title"`
	Description string               `json:"description"`
	Completed   httputils.StrictBool `json:"completed"`
}

// TodoResponse is a todo as returned to clients.
type TodoResponse struct {
	ID          string    `json:"id"`
	Title       string    `json:"title"`
	Description string    `json:"description"`
	Completed   bool      `json:"completed"`
	CreatedAt   time.Time `json:"created_at"`
}

// TodoFromDomain maps a todo to its response.
func TodoFromDomain(t coredomain.Todo) TodoResponse {
	return TodoResponse{
		ID:          t.ID,
		Title:       t.Title,
		Description: t.Description,
		Completed:   t.Completed,
		CreatedAt:   t.CreatedAt,
	}
}
