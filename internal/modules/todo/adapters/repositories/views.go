package postgres

import (
	"context"
	"encoding/json"

	core "go-foundry/internal/modules/core/ports"
	"go-foundry/internal/modules/todo/ports"
	"go-foundry/internal/platform/database"
	"go-foundry/internal/platform/database/models"
	"go-foundry/internal/shared/pagination"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func (r *TodoRepository) LockViewMember(ctx context.Context, a core.Access) (bool, error) {
	db, e := r.work(ctx, a.TenantID)
	if e != nil {
		return false, e
	}
	var role string
	res := db.Raw("SELECT role FROM tenant_memberships WHERE tenant_id=? AND user_id=? AND status='active' FOR SHARE", a.TenantID, a.ActorID).Scan(&role)
	if res.Error != nil {
		return false, database.ClassifyError(ctx, res.Error)
	}
	if res.RowsAffected == 0 {
		return false, ports.ErrViewMissing
	}
	return role == "owner" || role == "admin", nil
}

func visible(db *gorm.DB, a core.Access) *gorm.DB {
	return db.Model(&models.TodoView{}).Where("tenant_id=? AND (creator_id=? OR shared)", a.TenantID, a.ActorID)
}

func decodeView(m models.TodoView) (ports.View, error) {
	v := ports.View{ID: m.ID, Name: m.Name, CreatorID: m.CreatorID, Shared: m.Shared, CreatedAt: m.CreatedAt.UTC()}
	err := json.Unmarshal([]byte(m.Filters), &v.Filters)
	return v, err
}

func (r *TodoRepository) GetView(ctx context.Context, a core.Access, id string, edit bool) (ports.View, error) {
	db, e := r.work(ctx, a.TenantID)
	if e != nil {
		return ports.View{}, e
	}
	q := visible(db, a).Where("id=?", id)
	strength := "SHARE"
	if edit {
		strength = "UPDATE"
	}
	var m models.TodoView
	res := q.Clauses(clause.Locking{Strength: strength}).Find(&m)
	if res.Error != nil {
		return ports.View{}, database.ClassifyError(ctx, res.Error)
	}
	if res.RowsAffected == 0 {
		return ports.View{}, ports.ErrViewMissing
	}
	return decodeView(m)
}

func (r *TodoRepository) WriteView(ctx context.Context, a core.Access, v ports.View, create bool) error {
	db, e := r.work(ctx, a.TenantID)
	if e != nil {
		return e
	}
	data, e := json.Marshal(v.Filters)
	if e != nil {
		return e
	}
	if create {
		return database.ClassifyError(ctx, db.Create(&models.TodoView{ID: v.ID, TenantID: string(a.TenantID), CreatorID: string(a.ActorID), Name: v.Name, Shared: v.Shared, Filters: string(data), CreatedAt: v.CreatedAt}).Error)
	}
	res := visible(db, a).Where("id=?", v.ID).Updates(map[string]any{"name": v.Name, "shared": v.Shared, "filters": string(data)})
	return viewResult(ctx, res)
}

func viewResult(ctx context.Context, res *gorm.DB) error {
	if res.Error != nil {
		return database.ClassifyError(ctx, res.Error)
	}
	if res.RowsAffected == 0 {
		return ports.ErrViewMissing
	}
	return nil
}

func (r *TodoRepository) DeleteView(ctx context.Context, a core.Access, id string) error {
	db, e := r.work(ctx, a.TenantID)
	if e != nil {
		return e
	}
	return viewResult(ctx, visible(db, a).Where("id=?", id).Delete(&models.TodoView{}))
}

func (r *TodoRepository) ListViews(ctx context.Context, a core.Access, p, size int) (ports.ViewPage, error) {
	var out ports.ViewPage
	db, e := r.work(ctx, a.TenantID)
	if e != nil {
		return out, e
	}
	var n int64
	if e = visible(db, a).Count(&n).Error; e != nil {
		return out, database.ClassifyError(ctx, e)
	}
	out.Count = int(n)
	start, end := pagination.Bounds(out.Count, p, size)
	if start == end {
		return out, nil
	}
	var rows []models.TodoView
	if e = visible(db, a).Order("created_at DESC,id DESC").Limit(size).Offset(start).Find(&rows).Error; e != nil {
		return out, database.ClassifyError(ctx, e)
	}
	for _, m := range rows {
		v, err := decodeView(m)
		if err != nil {
			return out, err
		}
		out.Items = append(out.Items, v)
	}
	return out, nil
}

// Hold referenced rows through both the list and count statements.
func (r *TodoRepository) LockReferences(ctx context.Context, w core.TenantID, f ports.TodoFilter) error {
	db, e := r.work(ctx, w)
	if e != nil {
		return e
	}
	for _, ref := range []struct {
		table string
		id    *string
	}{{"projects", f.ProjectID}, {"milestones", f.MilestoneID}, {"labels", f.LabelID}} {
		if ref.id == nil {
			continue
		}
		q := db.Table(ref.table).Select("id").Where("tenant_id=? AND id=?", w, *ref.id)
		if ref.table == "milestones" && f.ProjectID != nil {
			q = q.Where("project_id=?", *f.ProjectID)
		}
		var row struct{ ID string }
		res := q.Clauses(clause.Locking{Strength: "KEY SHARE"}).Find(&row)
		if res.Error != nil {
			return database.ClassifyError(ctx, res.Error)
		}
		if res.RowsAffected == 0 {
			return ports.ErrStaleView
		}
	}
	return nil
}
