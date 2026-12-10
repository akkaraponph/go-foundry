package postgres

import (
	"context"

	coreports "go-foundry/internal/modules/core/ports"
	"go-foundry/internal/modules/todo/domain"
	"go-foundry/internal/modules/todo/ports"
	"go-foundry/internal/platform/database"
	"go-foundry/internal/platform/database/models"
	apperrors "go-foundry/internal/shared/errors"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var _ ports.TenantProjectRepository = (*TodoRepository)(nil)

var (
	errProjectNotFound   = apperrors.NotFound("project.not_found", "project not found")
	errMilestoneNotFound = apperrors.NotFound("milestone.not_found", "milestone not found in project")
)

func (r *TodoRepository) CreateProject(ctx context.Context, tenantID coreports.TenantID, project domain.Project) error {
	tx, err := r.work(ctx, tenantID)
	if err != nil {
		return err
	}
	row := models.Project{
		ID: project.ID, TenantID: string(tenantID), Name: project.Name, Description: project.Description,
		Status: string(project.Status), CreatedAt: project.CreatedAt, UpdatedAt: project.UpdatedAt,
	}
	return database.ClassifyError(ctx, tx.Create(&row).Error)
}

func (r *TodoRepository) GetProject(ctx context.Context, tenantID coreports.TenantID, projectID string) (domain.Project, error) {
	tx, err := r.work(ctx, tenantID)
	if err != nil {
		return domain.Project{}, err
	}
	var row models.Project
	result := tx.Where("tenant_id = ? AND id = ?", string(tenantID), projectID).Find(&row)
	if err := projectResultError(ctx, result, errProjectNotFound); err != nil {
		return domain.Project{}, err
	}
	return toDomainProject(row), nil
}

func (r *TodoRepository) ListProjects(ctx context.Context, tenantID coreports.TenantID, offset, limit int) ([]domain.Project, error) {
	tx, err := r.work(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	var rows []models.Project
	if err := tx.Where("tenant_id = ?", string(tenantID)).Order("id ASC").Offset(offset).Limit(limit).Find(&rows).Error; err != nil {
		return nil, database.ClassifyError(ctx, err)
	}
	out := make([]domain.Project, 0, len(rows))
	for _, row := range rows {
		out = append(out, toDomainProject(row))
	}
	return out, nil
}

func (r *TodoRepository) CountProjects(ctx context.Context, tenantID coreports.TenantID) (int, error) {
	tx, err := r.work(ctx, tenantID)
	if err != nil {
		return 0, err
	}
	var count int64
	if err := tx.Model(&models.Project{}).Where("tenant_id = ?", string(tenantID)).Count(&count).Error; err != nil {
		return 0, database.ClassifyError(ctx, err)
	}
	return int(count), nil
}

func (r *TodoRepository) UpdateProject(ctx context.Context, tenantID coreports.TenantID, project domain.Project) (domain.Project, error) {
	tx, err := r.work(ctx, tenantID)
	if err != nil {
		return domain.Project{}, err
	}
	fields := map[string]any{
		"name": project.Name, "description": project.Description,
		"updated_at": gorm.Expr("GREATEST(updated_at, ?)", project.UpdatedAt),
	}
	if project.Status != "" {
		fields["status"] = string(project.Status)
	}
	var row models.Project
	result := tx.Model(&row).Clauses(clause.Returning{}).
		Where("tenant_id = ? AND id = ?", string(tenantID), project.ID).Updates(fields)
	if err := projectResultError(ctx, result, errProjectNotFound); err != nil {
		return domain.Project{}, err
	}
	return toDomainProject(row), nil
}

func (r *TodoRepository) DeleteProject(ctx context.Context, tenantID coreports.TenantID, projectID string) error {
	tx, err := r.work(ctx, tenantID)
	if err != nil {
		return err
	}
	result := tx.Where("tenant_id = ? AND id = ?", string(tenantID), projectID).Delete(&models.Project{})
	return projectResultError(ctx, result, errProjectNotFound)
}

func (r *TodoRepository) LockProject(ctx context.Context, tenantID coreports.TenantID, projectID string) error {
	tx, err := r.work(ctx, tenantID)
	if err != nil {
		return err
	}
	result := tx.Select("id").Clauses(clause.Locking{Strength: "KEY SHARE"}).
		Where("tenant_id = ? AND id = ?", string(tenantID), projectID).Find(&models.Project{})
	return projectResultError(ctx, result, errProjectNotFound)
}

func (r *TodoRepository) CreateMilestone(ctx context.Context, tenantID coreports.TenantID, milestone domain.Milestone) error {
	tx, err := r.work(ctx, tenantID)
	if err != nil {
		return err
	}
	row := models.Milestone{
		ID: milestone.ID, TenantID: string(tenantID), ProjectID: milestone.ProjectID, Title: milestone.Title,
		Description: milestone.Description, DueAt: milestone.DueAt, Completed: milestone.Completed,
	}
	return database.ClassifyError(ctx, tx.Create(&row).Error)
}

func (r *TodoRepository) GetMilestone(ctx context.Context, tenantID coreports.TenantID, projectID, milestoneID string) (domain.Milestone, error) {
	tx, err := r.work(ctx, tenantID)
	if err != nil {
		return domain.Milestone{}, err
	}
	var row models.Milestone
	result := tx.Where("tenant_id = ? AND project_id = ? AND id = ?", string(tenantID), projectID, milestoneID).Find(&row)
	if err := projectResultError(ctx, result, errMilestoneNotFound); err != nil {
		return domain.Milestone{}, err
	}
	return toDomainMilestone(row), nil
}

func (r *TodoRepository) ListMilestones(ctx context.Context, tenantID coreports.TenantID, projectID string, offset, limit int) ([]domain.Milestone, error) {
	tx, err := r.work(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	var rows []models.Milestone
	if err := tx.Where("tenant_id = ? AND project_id = ?", string(tenantID), projectID).
		Order("id ASC").Offset(offset).Limit(limit).Find(&rows).Error; err != nil {
		return nil, database.ClassifyError(ctx, err)
	}
	out := make([]domain.Milestone, 0, len(rows))
	for _, row := range rows {
		out = append(out, toDomainMilestone(row))
	}
	return out, nil
}

func (r *TodoRepository) CountMilestones(ctx context.Context, tenantID coreports.TenantID, projectID string) (int, error) {
	tx, err := r.work(ctx, tenantID)
	if err != nil {
		return 0, err
	}
	var count int64
	if err := tx.Model(&models.Milestone{}).Where("tenant_id = ? AND project_id = ?", string(tenantID), projectID).Count(&count).Error; err != nil {
		return 0, database.ClassifyError(ctx, err)
	}
	return int(count), nil
}

func (r *TodoRepository) UpdateMilestone(ctx context.Context, tenantID coreports.TenantID, milestone domain.Milestone) (domain.Milestone, error) {
	tx, err := r.work(ctx, tenantID)
	if err != nil {
		return domain.Milestone{}, err
	}
	var row models.Milestone
	result := tx.Model(&row).Clauses(clause.Returning{}).
		Where("tenant_id = ? AND project_id = ? AND id = ?", string(tenantID), milestone.ProjectID, milestone.ID).
		Updates(map[string]any{
			"title": milestone.Title, "description": milestone.Description,
			"due_at": milestone.DueAt, "completed": milestone.Completed,
		})
	if err := projectResultError(ctx, result, errMilestoneNotFound); err != nil {
		return domain.Milestone{}, err
	}
	return toDomainMilestone(row), nil
}

func (r *TodoRepository) DeleteMilestone(ctx context.Context, tenantID coreports.TenantID, projectID, milestoneID string) error {
	tx, err := r.work(ctx, tenantID)
	if err != nil {
		return err
	}
	// Match assignment lock order and serialize with a deleting project.
	if err := r.LockProject(ctx, tenantID, projectID); err != nil {
		return err
	}
	result := tx.Where("tenant_id = ? AND project_id = ? AND id = ?", string(tenantID), projectID, milestoneID).Delete(&models.Milestone{})
	return projectResultError(ctx, result, errMilestoneNotFound)
}

func (r *TodoRepository) LockMilestone(ctx context.Context, tenantID coreports.TenantID, projectID, milestoneID string) error {
	tx, err := r.work(ctx, tenantID)
	if err != nil {
		return err
	}
	result := tx.Select("id").Clauses(clause.Locking{Strength: "KEY SHARE"}).
		Where("tenant_id = ? AND project_id = ? AND id = ?", string(tenantID), projectID, milestoneID).Find(&models.Milestone{})
	return projectResultError(ctx, result, errMilestoneNotFound)
}

func projectResultError(ctx context.Context, res *gorm.DB, notFound error) error {
	if res.Error != nil {
		return database.ClassifyError(ctx, res.Error)
	}
	if res.RowsAffected == 0 {
		return notFound
	}
	return nil
}

func toDomainProject(row models.Project) domain.Project {
	return domain.Project{
		ID: row.ID, WorkspaceID: row.TenantID, Name: row.Name, Description: row.Description,
		Status: domain.ProjectStatus(row.Status), CreatedAt: row.CreatedAt.UTC(), UpdatedAt: row.UpdatedAt.UTC(),
	}
}

func toDomainMilestone(row models.Milestone) domain.Milestone {
	return domain.Milestone{
		ID: row.ID, WorkspaceID: row.TenantID, ProjectID: row.ProjectID, Title: row.Title,
		Description: row.Description, DueAt: utcTimePtr(row.DueAt), Completed: row.Completed,
	}
}
