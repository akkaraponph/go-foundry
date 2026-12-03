package ports

import (
	coredomain "golang-hexagonal-base/internal/modules/core/domain"
	coreports "golang-hexagonal-base/internal/modules/core/ports"
)

// TodoInput aliases the core TodoInput contract so callers share one editable shape.
type TodoInput = coreports.TodoInput

// TodoPage pairs one page of todos with the workspace's total todo count.
type TodoPage struct {
	Items []coredomain.Todo
	Count int
}
