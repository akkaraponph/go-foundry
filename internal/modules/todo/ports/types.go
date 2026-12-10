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
	LabelID     *string
	ProjectID   *string
	MilestoneID *string
	AssigneeID  *string
	Unassigned  *bool
	Completed   *bool
	DueBefore   *time.Time
	DueAfter    *time.Time
	HasDueDate  *bool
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
