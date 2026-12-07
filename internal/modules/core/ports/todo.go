package ports

import (
	"errors"
	"time"
)

var (
	ErrTodoNotFound          = errors.New("todo not found")
	ErrTodoAssigneeNotMember = errors.New("assignee must be an active workspace member")
)

// TodoInput contains the complete editable fields for a todo.
type TodoInput struct {
	Title       string
	Description string
	Completed   bool
	AssigneeID  *string
	DueAt       *time.Time
}
