package ports

import (
	coredomain "go-foundry/internal/modules/core/domain"
	coreports "go-foundry/internal/modules/core/ports"
)

// TodoInput aliases the core TodoInput contract so callers share one editable shape.
type TodoInput = coreports.TodoInput

// TodoPage pairs one page of todos with the workspace's total todo count.
type TodoPage struct {
	Items []coredomain.Todo
	Count int
}
