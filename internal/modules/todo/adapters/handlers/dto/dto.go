// Package dto holds the HTTP request and response shapes for the todo handlers.
package dto

import (
	"encoding/json"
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
	AssigneeID  *string              `json:"assignee_id"`
	DueAt       *string              `json:"due_at"`
	ProjectID   OptionalID           `json:"project_id"`
	MilestoneID OptionalID           `json:"milestone_id"`
}

// OptionalID preserves the difference between a missing property and JSON null.
type OptionalID struct {
	Value *string
	Set   bool
}

func (id *OptionalID) UnmarshalJSON(data []byte) error {
	id.Set = true
	return json.Unmarshal(data, &id.Value)
}

// TodoResponse is a todo as returned to clients.
type TodoResponse struct {
	ID          string     `json:"id"`
	Title       string     `json:"title"`
	Description string     `json:"description"`
	Completed   bool       `json:"completed"`
	AssigneeID  *string    `json:"assignee_id"`
	DueAt       *time.Time `json:"due_at"`
	ProjectID   *string    `json:"project_id"`
	MilestoneID *string    `json:"milestone_id"`
	CreatedAt   time.Time  `json:"created_at"`
}

// TodoFromDomain maps a todo to its response.
func TodoFromDomain(t coredomain.Todo) TodoResponse {
	var assigneeID *string
	if t.AssigneeID != nil {
		id := *t.AssigneeID
		assigneeID = &id
	}
	var dueAt *time.Time
	if t.DueAt != nil {
		utc := t.DueAt.UTC()
		dueAt = &utc
	}
	return TodoResponse{
		ID:          t.ID,
		Title:       t.Title,
		Description: t.Description,
		Completed:   t.Completed,
		AssigneeID:  assigneeID,
		DueAt:       dueAt,
		ProjectID:   t.ProjectID,
		MilestoneID: t.MilestoneID,
		CreatedAt:   t.CreatedAt,
	}
}
