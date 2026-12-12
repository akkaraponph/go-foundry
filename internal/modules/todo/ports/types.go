package ports

import (
	"time"

	coredomain "go-foundry/internal/modules/core/domain"
	coreports "go-foundry/internal/modules/core/ports"
)

// TodoInput aliases the core TodoInput contract so callers share one editable shape.
type TodoInput = coreports.TodoInput

// TodoFilter narrows workspace todo listings. Nil fields impose no filter.
type TodoFilter struct {
	Search      string     `json:"search,omitempty"`
	Sort        string     `json:"sort,omitempty"`
	LabelID     *string    `json:"label_id,omitempty"`
	ProjectID   *string    `json:"project_id,omitempty"`
	MilestoneID *string    `json:"milestone_id,omitempty"`
	AssigneeID  *string    `json:"assignee_id,omitempty"`
	Unassigned  *bool      `json:"unassigned,omitempty"`
	Completed   *bool      `json:"completed,omitempty"`
	DueBefore   *time.Time `json:"due_before,omitempty"`
	DueAfter    *time.Time `json:"due_after,omitempty"`
	HasDueDate  *bool      `json:"has_due_date,omitempty"`
}

// PreviousTodoAssignment is the expected state when a write changes the
// project or milestone. Nil expectations on UpdateTodo preserve both fields.
type PreviousTodoAssignment struct {
	ProjectID   *string
	MilestoneID *string
}

// TodoPage pairs one page of todos with the workspace's matching todo count.
type TodoPage struct {
	Items []coredomain.Todo
	Count int
}
