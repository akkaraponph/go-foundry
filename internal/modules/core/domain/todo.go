package domain

import (
	"errors"
	"strings"
	"time"
)

var (
	ErrInvalidTodo   = errors.New("invalid todo")
	ErrInvalidTodoID = errors.New("invalid todo id")
)

// Todo represents a task and its completion state.
type Todo struct {
	ID          string
	Title       string
	Description string
	Completed   bool
	CreatedAt   time.Time
}

// NewTodo validates and normalizes a task and its completion state.
func NewTodo(id string, title, description string, completed bool, createdAt time.Time) (Todo, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return Todo{}, ErrInvalidTodoID
	}
	title = strings.TrimSpace(title)
	if title == "" {
		return Todo{}, ErrInvalidTodo
	}
	return Todo{ID: id, Title: title, Description: strings.TrimSpace(description), Completed: completed, CreatedAt: createdAt.UTC()}, nil
}
