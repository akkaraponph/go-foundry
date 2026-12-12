package domain

import (
	"errors"
	"strings"
	"time"
)

var (
	ErrInvalidTodo         = errors.New("invalid todo")
	ErrInvalidTodoID       = errors.New("invalid todo id")
	ErrInvalidTodoAssignee = errors.New("invalid todo assignee")
)

// Todo represents a task and its completion state.
type Todo struct {
	Recurrence  *Recurrence
	ID          string
	Title       string
	Description string
	Completed   bool
	AssigneeID  *string
	DueAt       *time.Time
	ProjectID   *string
	MilestoneID *string
	CreatedAt   time.Time
}

// NewTodo validates and normalizes a task and its completion state.
func NewTodo(id string, title, description string, completed bool, createdAt time.Time) (Todo, error) {
	return NewTodoWithDetails(id, title, description, completed, nil, nil, createdAt)
}

// NewTodoWithDetails validates and normalizes a task including optional
// workspace assignee and UTC due date.
func NewTodoWithDetails(
	id string,
	title, description string,
	completed bool,
	assigneeID *string,
	dueAt *time.Time,
	createdAt time.Time,
) (Todo, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return Todo{}, ErrInvalidTodoID
	}
	title = strings.TrimSpace(title)
	if title == "" {
		return Todo{}, ErrInvalidTodo
	}
	var normalizedAssignee *string
	if assigneeID != nil {
		trimmed := strings.TrimSpace(*assigneeID)
		if trimmed == "" {
			return Todo{}, ErrInvalidTodoAssignee
		}
		normalizedAssignee = &trimmed
	}
	var normalizedDueAt *time.Time
	if dueAt != nil {
		utc := dueAt.UTC()
		normalizedDueAt = &utc
	}
	return Todo{
		ID:          id,
		Title:       title,
		Description: strings.TrimSpace(description),
		Completed:   completed,
		AssigneeID:  normalizedAssignee,
		DueAt:       normalizedDueAt,
		CreatedAt:   createdAt.UTC(),
	}, nil
}
