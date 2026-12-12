package ports

import (
	"errors"
	"time"

	"go-foundry/internal/modules/core/domain"
)

var (
	ErrTodoNotFound          = errors.New("todo not found")
	ErrTodoAssignmentChanged = errors.New("todo project assignment changed concurrently")
	ErrTodoAssigneeNotMember = errors.New("assignee must be an active workspace member")
)

// TodoInput contains the complete editable fields for a todo.
type TodoInput struct {
	Recurrence    *domain.Recurrence
	RecurrenceSet bool
	Title         string
	Description   string
	Completed     bool
	AssigneeID    *string
	DueAt         *time.Time
	ProjectID     *string
	MilestoneID   *string

	// A non-nil ID or an explicit Set flag changes that field. A Set flag
	// with a nil ID clears it, and a missing field is preserved on update.
	ProjectIDSet   bool
	MilestoneIDSet bool
}
