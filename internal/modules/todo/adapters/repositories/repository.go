package postgres

import (
	"context"
	"errors"
	"math"
	"time"

	coredomain "go-foundry/internal/modules/core/domain"
	coreports "go-foundry/internal/modules/core/ports"
	"go-foundry/internal/modules/todo/ports"
	"go-foundry/internal/platform/database"
	"go-foundry/internal/platform/database/models"
	"go-foundry/internal/platform/database/store"
	"go-foundry/internal/shared/helpers"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var _ ports.TenantTodoRepository = (*TodoRepository)(nil)

// TodoRepository persists workspace-scoped todos in PostgreSQL.
type TodoRepository struct {
	uow *store.UnitOfWork
}

// NewTodoRepository constructs a PostgreSQL todo repository bound to uow's database
// handle, so it always joins the transaction uow.UnitOfWork opened.
func NewTodoRepository(uow *store.UnitOfWork) *TodoRepository {
	return &TodoRepository{uow: uow}
}

// work returns the handle of the open transaction bound to tenantID. It fails
// closed: outside a transaction, or in one bound to another tenant, it never
// falls back to the unscoped root connection.
func (r *TodoRepository) work(ctx context.Context, tenantID coreports.TenantID) (*gorm.DB, error) {
	tx, inTx, err := store.Work(ctx, r.uow.DB())
	if err != nil {
		return nil, err
	}
	if !inTx {
		return nil, helpers.ErrMissingTenantScope
	}
	if err := helpers.RequireTenant(ctx, r.uow.DB(), tenantID); err != nil {
		return nil, err
	}
	return tx, nil
}

func (r *TodoRepository) CreateTodo(ctx context.Context, tenantID coreports.TenantID, todo coredomain.Todo) error {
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
		AssigneeID:  cloneStringPtr(todo.AssigneeID),
		DueAt:       utcTimePtr(todo.DueAt),
		ProjectID:   todo.ProjectID,
		MilestoneID: todo.MilestoneID,
		CreatedAt:   todo.CreatedAt.UTC(),
	}
	if rule := todo.Recurrence; rule != nil {
		row.Frequency = &rule.Frequency
		row.RecurrenceInterval = &rule.Interval
		row.EndsOn = rule.EndsOn
	}
	if err := tx.Create(&row).Error; err != nil {
		return database.ClassifyError(ctx, err)
	}
	return nil
}

func (r *TodoRepository) GetTodoByID(ctx context.Context, tenantID coreports.TenantID, id string) (coredomain.Todo, error) {
	tx, err := r.work(ctx, tenantID)
	if err != nil {
		return coredomain.Todo{}, err
	}
	var row models.Todo
	if err := tx.
		Select("id", "tenant_id", "title", "description", "completed", "assignee_id", "due_at", "project_id", "milestone_id", "created_at", "frequency", "recurrence_interval", "ends_on").
		Where("tenant_id = ? AND id = ?", string(tenantID), id).
		Take(&row).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return coredomain.Todo{}, coreports.ErrTodoNotFound
		}
		return coredomain.Todo{}, database.ClassifyError(ctx, err)
	}
	return toDomainTodo(row), nil
}

func (r *TodoRepository) ListTodos(ctx context.Context, tenantID coreports.TenantID, filter ports.TodoFilter, page, pageSize int) ([]coredomain.Todo, error) {
	tx, err := r.work(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	// A valid page can still exceed the largest offset PostgreSQL can represent.
	if pageSize > 0 && page-1 > math.MaxInt/pageSize {
		return []coredomain.Todo{}, nil
	}
	offset := (page - 1) * pageSize
	var rows []models.Todo
	if err := applyTodoFilter(
		tx.Select("id", "tenant_id", "title", "description", "completed", "assignee_id", "due_at", "project_id", "milestone_id", "created_at", "frequency", "recurrence_interval", "ends_on"),
		tenantID,
		filter,
	).
		Order(todoOrder(filter.Sort)).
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

func (r *TodoRepository) CountTodos(ctx context.Context, tenantID coreports.TenantID, filter ports.TodoFilter) (int, error) {
	tx, err := r.work(ctx, tenantID)
	if err != nil {
		return 0, err
	}
	var count int64
	if err := applyTodoFilter(tx.Model(&models.Todo{}), tenantID, filter).
		Count(&count).Error; err != nil {
		return 0, database.ClassifyError(ctx, err)
	}
	return int(count), nil
}

func (r *TodoRepository) UpdateTodo(ctx context.Context, tenantID coreports.TenantID, todo coredomain.Todo, previous *ports.PreviousTodoAssignment) (coredomain.Todo, error) {
	tx, err := r.work(ctx, tenantID)
	if err != nil {
		return coredomain.Todo{}, err
	}
	fields := map[string]any{
		"title": todo.Title, "description": todo.Description, "completed": todo.Completed,
		"assignee_id": todo.AssigneeID, "due_at": todo.DueAt,
	}
	fields["frequency"], fields["recurrence_interval"], fields["ends_on"] = nil, nil, nil
	if rule := todo.Recurrence; rule != nil {
		fields["frequency"], fields["recurrence_interval"], fields["ends_on"] = rule.Frequency, rule.Interval, rule.EndsOn
	}
	var row models.Todo
	query := tx.Model(&row).Clauses(clause.Returning{}).
		Where("tenant_id = ? AND id = ?", string(tenantID), todo.ID)
	if previous != nil {
		// Do not overwrite a concurrent reassignment or a cascade that
		// changed the association on which this update was based.
		query = query.Where("project_id IS NOT DISTINCT FROM ? AND milestone_id IS NOT DISTINCT FROM ?",
			previous.ProjectID, previous.MilestoneID)
		fields["project_id"] = todo.ProjectID
		fields["milestone_id"] = todo.MilestoneID
	}
	res := query.Updates(fields)
	if res.Error != nil {
		return coredomain.Todo{}, database.ClassifyError(ctx, res.Error)
	}
	if res.RowsAffected == 0 {
		if previous == nil {
			return coredomain.Todo{}, coreports.ErrTodoNotFound
		}
		if _, err := r.GetTodoByID(ctx, tenantID, todo.ID); err != nil {
			return coredomain.Todo{}, err
		}
		return coredomain.Todo{}, coreports.ErrTodoAssignmentChanged
	}
	return toDomainTodo(row), nil
}

func (r *TodoRepository) DeleteTodo(ctx context.Context, tenantID coreports.TenantID, id string) error {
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

func (r *TodoRepository) LockActiveAssignee(ctx context.Context, tenantID coreports.TenantID, assigneeID coreports.UserID) (bool, error) {
	tx, err := r.work(ctx, tenantID)
	if err != nil {
		return false, err
	}
	var found int
	if err := tx.Raw(`
		SELECT 1
		FROM tenant_memberships
		WHERE tenant_id = ?
		  AND user_id = ?
		  AND status = 'active'
		FOR SHARE
	`, string(tenantID), string(assigneeID)).Scan(&found).Error; err != nil {
		return false, database.ClassifyError(ctx, err)
	}
	return found == 1, nil
}

func (r *TodoRepository) UnassignMemberTodos(ctx context.Context, tenantID coreports.TenantID, assigneeID coreports.UserID) error {
	tx, err := r.work(ctx, tenantID)
	if err != nil {
		return err
	}
	res := tx.Model(&models.Todo{}).
		Where("tenant_id = ? AND assignee_id = ?", string(tenantID), string(assigneeID)).
		Update("assignee_id", nil)
	if res.Error != nil {
		return database.ClassifyError(ctx, res.Error)
	}
	return nil
}

func applyTodoFilter(query *gorm.DB, tenantID coreports.TenantID, filter ports.TodoFilter) *gorm.DB {
	query = query.Where("tenant_id = ?", string(tenantID))
	if filter.Search != "" {
		query = query.Where("(strpos(lower(title),lower(?))>0 OR strpos(lower(description),lower(?))>0)", filter.Search, filter.Search)
	}
	if filter.LabelID != nil {
		query = query.Where(`EXISTS (
			SELECT 1 FROM todo_labels
			WHERE todo_labels.tenant_id = todos.tenant_id
			  AND todo_labels.todo_id = todos.id
			  AND todo_labels.label_id = ?
		)`, *filter.LabelID)
	}
	if filter.ProjectID != nil {
		query = query.Where("project_id = ?", *filter.ProjectID)
	}
	if filter.MilestoneID != nil {
		query = query.Where("milestone_id = ?", *filter.MilestoneID)
	}
	if filter.AssigneeID != nil {
		query = query.Where("assignee_id = ?", *filter.AssigneeID)
	}
	if filter.Unassigned != nil {
		if *filter.Unassigned {
			query = query.Where("assignee_id IS NULL")
		} else {
			query = query.Where("assignee_id IS NOT NULL")
		}
	}
	if filter.Completed != nil {
		query = query.Where("completed = ?", *filter.Completed)
	}
	if filter.HasDueDate != nil {
		if *filter.HasDueDate {
			query = query.Where("due_at IS NOT NULL")
		} else {
			query = query.Where("due_at IS NULL")
		}
	}
	if filter.DueBefore != nil {
		query = query.Where("due_at IS NOT NULL AND due_at <= ?", filter.DueBefore.UTC())
	}
	if filter.DueAfter != nil {
		query = query.Where("due_at IS NOT NULL AND due_at >= ?", filter.DueAfter.UTC())
	}
	return query
}

func toDomainTodo(row models.Todo) coredomain.Todo {
	var rule *coredomain.Recurrence
	if row.Frequency != nil && row.RecurrenceInterval != nil {
		rule = &coredomain.Recurrence{Frequency: *row.Frequency, Interval: *row.RecurrenceInterval, EndsOn: row.EndsOn}
	}
	return coredomain.Todo{
		Recurrence:  rule,
		ID:          row.ID,
		Title:       row.Title,
		Description: row.Description,
		Completed:   row.Completed,
		AssigneeID:  cloneStringPtr(row.AssigneeID),
		DueAt:       utcTimePtr(row.DueAt),
		ProjectID:   row.ProjectID,
		MilestoneID: row.MilestoneID,
		CreatedAt:   row.CreatedAt.UTC(),
	}
}

func cloneStringPtr(v *string) *string {
	if v == nil {
		return nil
	}
	s := *v
	return &s
}

func utcTimePtr(v *time.Time) *time.Time {
	if v == nil {
		return nil
	}
	t := v.UTC()
	return &t
}

// Only constants from this allowlist can reach ORDER BY.
func todoOrder(sort string) string {
	switch sort {
	case "created_at":
		return "created_at ASC, id ASC"
	case "-created_at":
		return "created_at DESC, id ASC"
	case "due_at":
		return "due_at ASC NULLS LAST, id ASC"
	case "-due_at":
		return "due_at DESC NULLS LAST, id ASC"
	case "title":
		return "title ASC, id ASC"
	case "-title":
		return "title DESC, id ASC"
	default:
		return "id ASC"
	}
}
