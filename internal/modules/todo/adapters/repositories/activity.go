package postgres

import (
	"context"

	"go-foundry/internal/modules/core/domain"
	core "go-foundry/internal/modules/core/ports"
	"go-foundry/internal/modules/todo/ports"
	"go-foundry/internal/platform/database"
	"go-foundry/internal/platform/database/inbox"
	"go-foundry/internal/platform/database/models"
	"go-foundry/internal/shared/pagination"

	"gorm.io/gorm/clause"
)

func (r *TodoRepository) LockTodo(ctx context.Context, w core.TenantID, id string) (domain.Todo, error) {
	db, e := r.work(ctx, w)
	if e != nil {
		return domain.Todo{}, e
	}
	var row models.Todo
	res := db.Clauses(clause.Locking{Strength: "UPDATE"}).Where("tenant_id=? AND id=?", w, id).Find(&row)
	if res.Error != nil {
		return domain.Todo{}, database.ClassifyError(ctx, res.Error)
	}
	if res.RowsAffected == 0 {
		return domain.Todo{}, core.ErrTodoNotFound
	}
	return toDomainTodo(row), nil
}

func (r *TodoRepository) RecordActivity(ctx context.Context, w core.TenantID, a ports.Activity, recipient string) error {
	db, e := r.work(ctx, w)
	if e != nil {
		return e
	}
	row := models.TodoActivity{ID: a.ID, TenantID: string(w), TodoID: a.TodoID, ActorID: a.ActorID, Kind: a.Kind, Body: a.Body, NextID: a.NextID, CreatedAt: a.CreatedAt}
	if e = db.Create(&row).Error; e != nil {
		return database.ClassifyError(ctx, e)
	}
	if recipient == "" {
		return nil
	}
	return inbox.InsertNotification(ctx, r.uow, models.Notification{RecipientID: recipient, TenantID: string(w), EventID: a.ID, Type: "todo." + a.Kind, ResourceID: a.TodoID, CreatedAt: a.CreatedAt})
}

func (r *TodoRepository) HasOccurrence(ctx context.Context, w core.TenantID, id string) (bool, error) {
	db, e := r.work(ctx, w)
	if e != nil {
		return false, e
	}
	var n int64
	e = db.Model(&models.TodoActivity{}).Where("tenant_id=? AND todo_id=? AND next_id IS NOT NULL", w, id).Count(&n).Error
	return n > 0, database.ClassifyError(ctx, e)
}

func (r *TodoRepository) CopyLabels(ctx context.Context, w core.TenantID, from, to string) error {
	db, e := r.work(ctx, w)
	if e != nil {
		return e
	}
	return database.ClassifyError(ctx, db.Exec("INSERT INTO todo_labels(tenant_id,todo_id,label_id) SELECT tenant_id,?,label_id FROM todo_labels WHERE tenant_id=? AND todo_id=?", to, w, from).Error)
}

func (r *TodoRepository) ListActivity(ctx context.Context, w core.TenantID, id string, p, size int) (ports.ActivityPage, error) {
	var page ports.ActivityPage
	db, e := r.work(ctx, w)
	if e != nil {
		return page, e
	}
	q := db.Table("todo_activities").Where("tenant_id=? AND todo_id=?", w, id)
	var n int64
	if e = q.Count(&n).Error; e != nil {
		return page, database.ClassifyError(ctx, e)
	}
	page.Count = int(n)
	start, end := pagination.Bounds(page.Count, p, size)
	if start == end {
		return page, nil
	}
	e = q.Order("created_at DESC,id DESC").Offset(start).Limit(size).Find(&page.Items).Error
	return page, database.ClassifyError(ctx, e)
}
