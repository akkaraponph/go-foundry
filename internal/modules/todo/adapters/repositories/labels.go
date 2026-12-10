package postgres

import (
	"context"
	"errors"

	coreports "go-foundry/internal/modules/core/ports"
	"go-foundry/internal/modules/todo/domain"
	"go-foundry/internal/modules/todo/ports"
	"go-foundry/internal/platform/database"
	"go-foundry/internal/platform/database/models"
	apperrors "go-foundry/internal/shared/errors"

	"github.com/jackc/pgx/v5/pgconn"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var _ ports.TenantLabelRepository = (*TodoRepository)(nil)

var (
	errLabelNotFound     = apperrors.NotFound("label.not_found", "label not found")
	errLabelNameConflict = apperrors.Conflict("label.name_conflict", "a label with that name already exists")
)

func (r *TodoRepository) CreateLabel(ctx context.Context, tenantID coreports.TenantID, label domain.Label) error {
	tx, err := r.work(ctx, tenantID)
	if err != nil {
		return err
	}
	row := models.Label{ID: label.ID, TenantID: string(tenantID), Name: label.Name, CreatedAt: label.CreatedAt}
	return classifyLabelError(ctx, tx.Create(&row).Error)
}

func (r *TodoRepository) ListLabels(ctx context.Context, tenantID coreports.TenantID, offset, limit int) ([]domain.Label, error) {
	tx, err := r.work(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	var rows []models.Label
	if err := tx.Where("tenant_id = ?", string(tenantID)).
		Order("id ASC").Offset(offset).Limit(limit).Find(&rows).Error; err != nil {
		return nil, database.ClassifyError(ctx, err)
	}
	labels := make([]domain.Label, 0, len(rows))
	for _, row := range rows {
		labels = append(labels, toDomainLabel(row))
	}
	return labels, nil
}

func (r *TodoRepository) CountLabels(ctx context.Context, tenantID coreports.TenantID) (int, error) {
	tx, err := r.work(ctx, tenantID)
	if err != nil {
		return 0, err
	}
	var count int64
	if err := tx.Model(&models.Label{}).Where("tenant_id = ?", string(tenantID)).Count(&count).Error; err != nil {
		return 0, database.ClassifyError(ctx, err)
	}
	return int(count), nil
}

func (r *TodoRepository) RenameLabel(ctx context.Context, tenantID coreports.TenantID, labelID, name string) (domain.Label, error) {
	tx, err := r.work(ctx, tenantID)
	if err != nil {
		return domain.Label{}, err
	}
	var row models.Label
	res := tx.Model(&row).Clauses(clause.Returning{}).
		Where("tenant_id = ? AND id = ?", string(tenantID), labelID).Update("name", name)
	if res.Error != nil {
		return domain.Label{}, classifyLabelError(ctx, res.Error)
	}
	if res.RowsAffected == 0 {
		return domain.Label{}, errLabelNotFound
	}
	return toDomainLabel(row), nil
}

func (r *TodoRepository) DeleteLabel(ctx context.Context, tenantID coreports.TenantID, labelID string) error {
	tx, err := r.work(ctx, tenantID)
	if err != nil {
		return err
	}
	res := tx.Where("tenant_id = ? AND id = ?", string(tenantID), labelID).Delete(&models.Label{})
	if res.Error != nil {
		return database.ClassifyError(ctx, res.Error)
	}
	if res.RowsAffected == 0 {
		return errLabelNotFound
	}
	return nil
}

func (r *TodoRepository) AttachTodoLabel(ctx context.Context, tenantID coreports.TenantID, todoID, labelID string) error {
	tx, err := r.work(ctx, tenantID)
	if err != nil {
		return err
	}
	if err := lockTodoAndLabel(ctx, tx, tenantID, todoID, labelID); err != nil {
		return err
	}
	row := models.TodoLabel{TenantID: string(tenantID), TodoID: todoID, LabelID: labelID}
	res := tx.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "tenant_id"}, {Name: "todo_id"}, {Name: "label_id"}},
		DoNothing: true,
	}).Create(&row)
	return database.ClassifyError(ctx, res.Error)
}

func (r *TodoRepository) RemoveTodoLabel(ctx context.Context, tenantID coreports.TenantID, todoID, labelID string) error {
	tx, err := r.work(ctx, tenantID)
	if err != nil {
		return err
	}
	if err := lockTodoAndLabel(ctx, tx, tenantID, todoID, labelID); err != nil {
		return err
	}
	res := tx.Where("tenant_id = ? AND todo_id = ? AND label_id = ?", string(tenantID), todoID, labelID).
		Delete(&models.TodoLabel{})
	return database.ClassifyError(ctx, res.Error)
}

// Lock both parent rows through commit so deletion cannot race the existence
// checks on either idempotent association operation.
func lockTodoAndLabel(ctx context.Context, tx *gorm.DB, tenantID coreports.TenantID, todoID, labelID string) error {
	todo := tx.Model(&models.Todo{}).Select("id").Clauses(clause.Locking{Strength: "KEY SHARE"}).
		Where("tenant_id = ? AND id = ?", string(tenantID), todoID).Find(&models.Todo{})
	if todo.Error != nil {
		return database.ClassifyError(ctx, todo.Error)
	}
	if todo.RowsAffected == 0 {
		return coreports.ErrTodoNotFound
	}
	label := tx.Model(&models.Label{}).Select("id").Clauses(clause.Locking{Strength: "KEY SHARE"}).
		Where("tenant_id = ? AND id = ?", string(tenantID), labelID).Find(&models.Label{})
	if label.Error != nil {
		return database.ClassifyError(ctx, label.Error)
	}
	if label.RowsAffected == 0 {
		return errLabelNotFound
	}
	return nil
}

func classifyLabelError(ctx context.Context, err error) error {
	classified := database.ClassifyError(ctx, err)
	if pgErr, ok := errors.AsType[*pgconn.PgError](classified); ok &&
		pgErr.Code == "23505" && pgErr.ConstraintName == "uq_labels_tenant_name" {
		return errLabelNameConflict.Wrap(classified)
	}
	return classified
}

func toDomainLabel(row models.Label) domain.Label {
	return domain.Label{ID: row.ID, WorkspaceID: row.TenantID, Name: row.Name, CreatedAt: row.CreatedAt.UTC()}
}
