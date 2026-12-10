package ports

import (
	"context"

	coreports "go-foundry/internal/modules/core/ports"
	"go-foundry/internal/modules/todo/domain"

	"github.com/samber/mo"
)

// LabelPage pairs one page of labels with the workspace's total label count.
type LabelPage struct {
	Items []domain.Label
	Count int
}

// TenantLabelService exposes label management and todo association use cases.
type TenantLabelService interface {
	CreateLabel(ctx context.Context, actor coreports.UserID, tenantID coreports.TenantID, name string) mo.Result[domain.Label]
	ListLabels(ctx context.Context, actor coreports.UserID, tenantID coreports.TenantID, page, pageSize int) mo.Result[LabelPage]
	RenameLabel(ctx context.Context, actor coreports.UserID, tenantID coreports.TenantID, labelID, name string) mo.Result[domain.Label]
	DeleteLabel(ctx context.Context, actor coreports.UserID, tenantID coreports.TenantID, labelID string) mo.Result[struct{}]
	AttachTodoLabel(ctx context.Context, actor coreports.UserID, tenantID coreports.TenantID, todoID, labelID string) mo.Result[struct{}]
	RemoveTodoLabel(ctx context.Context, actor coreports.UserID, tenantID coreports.TenantID, todoID, labelID string) mo.Result[struct{}]
}

// TenantLabelRepository persists labels and todo associations in a bound workspace transaction.
type TenantLabelRepository interface {
	CreateLabel(ctx context.Context, tenantID coreports.TenantID, label domain.Label) error
	ListLabels(ctx context.Context, tenantID coreports.TenantID, offset, limit int) ([]domain.Label, error)
	CountLabels(ctx context.Context, tenantID coreports.TenantID) (int, error)
	RenameLabel(ctx context.Context, tenantID coreports.TenantID, labelID, name string) (domain.Label, error)
	DeleteLabel(ctx context.Context, tenantID coreports.TenantID, labelID string) error
	AttachTodoLabel(ctx context.Context, tenantID coreports.TenantID, todoID, labelID string) error
	RemoveTodoLabel(ctx context.Context, tenantID coreports.TenantID, todoID, labelID string) error
}
