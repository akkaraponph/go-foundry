package postgres

import (
	"context"
	"errors"

	coredomain "golang-hexagonal-base/internal/modules/core/domain"
	coreports "golang-hexagonal-base/internal/modules/core/ports"
	tenant "golang-hexagonal-base/internal/modules/tenant/domain"
	"golang-hexagonal-base/internal/modules/todo/ports"
	"golang-hexagonal-base/internal/platform/database"
	"golang-hexagonal-base/internal/platform/database/models"
	"golang-hexagonal-base/internal/platform/database/store"
	"golang-hexagonal-base/internal/shared/serviceopt"
	"gorm.io/gorm"
)

var _ ports.TenantTodoRepository = (*TodoRepositoryImpl)(nil)

// TodoRepositoryImpl persists workspace-scoped todos in PostgreSQL.
type TodoRepositoryImpl struct {
	uow *store.UnitOfWork
}

// NewRepository constructs a PostgreSQL todo repository bound to uow's database
// handle, so it always joins the transaction uow.UnitOfWork opened.
func NewRepository(uow *store.UnitOfWork) ports.TenantTodoRepository {
	return &TodoRepositoryImpl{uow: uow}
}

// work returns the handle of the open transaction bound to tenantID. It fails
// closed: outside a transaction, or in one bound to another tenant, it never
// falls back to the unscoped root connection.
func (r *TodoRepositoryImpl) work(ctx context.Context, tenantID tenant.TenantID) (*gorm.DB, error) {
	tx, inTx, err := store.Work(ctx, r.uow.DB())
	if err != nil {
		return nil, err
	}
	if !inTx {
		return nil, serviceopt.ErrMissingTenantScope
	}
	if err := serviceopt.RequireTenant(ctx, r.uow.DB(), tenantID); err != nil {
		return nil, err
	}
	return tx, nil
}

func (r *TodoRepositoryImpl) CreateTodo(ctx context.Context, tenantID tenant.TenantID, todo coredomain.Todo) error {
	tx, err := r.work(ctx, tenantID)
	if err != nil {
		return err
	}
	tid := string(tenantID)
	row := models.Todo{
		ID:          todo.ID,
		TenantID:    &tid,
		Title:       todo.Title,
		Description: todo.Description,
		Completed:   todo.Completed,
		CreatedAt:   todo.CreatedAt.UTC(),
	}
	if err := tx.Create(&row).Error; err != nil {
		return database.ClassifyError(ctx, err)
	}
	return nil
}

func (r *TodoRepositoryImpl) GetTodoByID(ctx context.Context, tenantID tenant.TenantID, id string) (coredomain.Todo, error) {
	tx, err := r.work(ctx, tenantID)
	if err != nil {
		return coredomain.Todo{}, err
	}
	var row models.Todo
	if err := tx.
		Select("id", "tenant_id", "title", "description", "completed", "created_at").
		Where("tenant_id = ? AND id = ?", string(tenantID), id).
		Take(&row).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return coredomain.Todo{}, coreports.ErrTodoNotFound
		}
		return coredomain.Todo{}, database.ClassifyError(ctx, err)
	}
	return toDomainTodo(row), nil
}

func (r *TodoRepositoryImpl) ListTodos(ctx context.Context, tenantID tenant.TenantID, page, pageSize int) ([]coredomain.Todo, error) {
	tx, err := r.work(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	offset := (page - 1) * pageSize
	var rows []models.Todo
	if err := tx.
		Select("id", "tenant_id", "title", "description", "completed", "created_at").
		Where("tenant_id = ?", string(tenantID)).
		Order("id ASC").
		Limit(pageSize).
		Offset(offset).
		Find(&rows).Error; err != nil {
		return nil, database.ClassifyError(ctx, err)
	}
	todos := make([]coredomain.Todo, 0, len(rows))
	for _, row := range rows {
		todos = append(todos, toDomainTodo(row))
	}
	return todos, nil
}

func (r *TodoRepositoryImpl) CountTodos(ctx context.Context, tenantID tenant.TenantID) (int, error) {
	tx, err := r.work(ctx, tenantID)
	if err != nil {
		return 0, err
	}
	var count int64
	if err := tx.Model(&models.Todo{}).
		Where("tenant_id = ?", string(tenantID)).
		Count(&count).Error; err != nil {
		return 0, database.ClassifyError(ctx, err)
	}
	return int(count), nil
}

func (r *TodoRepositoryImpl) UpdateTodo(ctx context.Context, tenantID tenant.TenantID, todo coredomain.Todo) error {
	tx, err := r.work(ctx, tenantID)
	if err != nil {
		return err
	}
	res := tx.Model(&models.Todo{}).
		Where("tenant_id = ? AND id = ?", string(tenantID), todo.ID).
		Updates(map[string]any{
			"title":       todo.Title,
			"description": todo.Description,
			"completed":   todo.Completed,
		})
	if res.Error != nil {
		return database.ClassifyError(ctx, res.Error)
	}
	if res.RowsAffected == 0 {
		return coreports.ErrTodoNotFound
	}
	return nil
}

func (r *TodoRepositoryImpl) DeleteTodo(ctx context.Context, tenantID tenant.TenantID, id string) error {
	tx, err := r.work(ctx, tenantID)
	if err != nil {
		return err
	}
	res := tx.Where("tenant_id = ? AND id = ?", string(tenantID), id).Delete(&models.Todo{})
	if res.Error != nil {
		return database.ClassifyError(ctx, res.Error)
	}
	if res.RowsAffected == 0 {
		return coreports.ErrTodoNotFound
	}
	return nil
}

func toDomainTodo(row models.Todo) coredomain.Todo {
	return coredomain.Todo{
		ID:          row.ID,
		Title:       row.Title,
		Description: row.Description,
		Completed:   row.Completed,
		CreatedAt:   row.CreatedAt.UTC(),
	}
}
