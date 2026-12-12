package ports

import (
	"context"

	coredomain "go-foundry/internal/modules/core/domain"
	coreports "go-foundry/internal/modules/core/ports"
)

// TenantTodoRepository persists workspace-scoped todos in PostgreSQL.
type TenantTodoRepository interface {
	ViewRepository
	LockTodo(context.Context, coreports.TenantID, string) (coredomain.Todo, error)
	RecordActivity(context.Context, coreports.TenantID, Activity, string) error
	HasOccurrence(context.Context, coreports.TenantID, string) (bool, error)
	CopyLabels(context.Context, coreports.TenantID, string, string) error
	ListActivity(context.Context, coreports.TenantID, string, int, int) (ActivityPage, error)
	CreateTodo(ctx context.Context, tenantID coreports.TenantID, todo coredomain.Todo) error
	GetTodoByID(ctx context.Context, tenantID coreports.TenantID, id string) (coredomain.Todo, error)
	ListTodos(ctx context.Context, tenantID coreports.TenantID, filter TodoFilter, page, pageSize int) ([]coredomain.Todo, error)
	CountTodos(ctx context.Context, tenantID coreports.TenantID, filter TodoFilter) (int, error)
	UpdateTodo(ctx context.Context, tenantID coreports.TenantID, todo coredomain.Todo, previous *PreviousTodoAssignment) (coredomain.Todo, error)
	DeleteTodo(ctx context.Context, tenantID coreports.TenantID, id string) error
	LockProject(ctx context.Context, tenantID coreports.TenantID, projectID string) error
	LockMilestone(ctx context.Context, tenantID coreports.TenantID, projectID, milestoneID string) error
	LockActiveAssignee(ctx context.Context, tenantID coreports.TenantID, assigneeID coreports.UserID) (bool, error)
	UnassignMemberTodos(ctx context.Context, tenantID coreports.TenantID, assigneeID coreports.UserID) error
}
