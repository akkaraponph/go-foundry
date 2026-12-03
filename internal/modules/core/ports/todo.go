package ports

import "errors"

var ErrTodoNotFound = errors.New("todo not found")

// TodoInput contains the complete editable fields for a todo.
type TodoInput struct {
	Title       string
	Description string
	Completed   bool
}
