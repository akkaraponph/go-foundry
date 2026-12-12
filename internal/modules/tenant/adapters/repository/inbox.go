package repository

import (
	"context"
	"time"

	"go-foundry/internal/modules/tenant/domain"
	"go-foundry/internal/modules/tenant/ports"
	"go-foundry/internal/platform/database"
	"go-foundry/internal/platform/database/inbox"
	"go-foundry/internal/platform/database/models"
	"go-foundry/internal/platform/database/store"
	"go-foundry/internal/shared/pagination"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func (r *WorkspaceRepository) control(ctx context.Context) (*gorm.DB, error) {
	db, ok, e := store.Work(ctx, r.uow.DB())
	if e != nil {
		return nil, e
	}
	if !ok {
		return nil, store.ErrMissingControlTx
	}
	return db, nil
}

func (r *WorkspaceRepository) LookupEmail(ctx context.Context, email string) (ports.UserID, error) {
	db, e := r.control(ctx)
	if e != nil {
		return "", e
	}
	var id string
	res := db.Raw("SELECT id FROM users WHERE lower(email)=lower(?)", email).Scan(&id)
	if res.Error != nil {
		return "", database.ClassifyError(ctx, res.Error)
	}
	if res.RowsAffected == 0 {
		return "", domain.ErrUserNotFound
	}
	return ports.UserID(id), nil
}

func (r *WorkspaceRepository) InsertInvitation(ctx context.Context, i domain.Invitation) error {
	db, e := r.control(ctx)
	if e != nil {
		return e
	}
	if e = db.Model(&models.Invitation{}).Where("tenant_id=? AND invited_user_id=? AND status='pending' AND expires_at<=?", i.TenantID, i.InvitedUserID, i.CreatedAt).Update("status", "expired").Error; e != nil {
		return database.ClassifyError(ctx, e)
	}
	res := db.Table("invitations").Clauses(clause.OnConflict{DoNothing: true}).Create(&i)
	if res.Error != nil {
		return database.ClassifyError(ctx, res.Error)
	}
	if res.RowsAffected == 0 {
		return domain.ErrPending
	}
	return inbox.InsertNotification(ctx, r.uow, models.Notification{RecipientID: string(i.InvitedUserID), TenantID: string(i.TenantID), Type: "invitation.received", EventID: i.ID, ResourceID: i.ID, CreatedAt: i.CreatedAt})
}

func (r *WorkspaceRepository) LockInvitation(ctx context.Context, w ports.TenantID, id string, target ports.UserID) (domain.Invitation, error) {
	var i domain.Invitation
	db, e := r.control(ctx)
	if e != nil {
		return i, e
	}
	q := db.Table("invitations").Where("tenant_id=? AND id=?", w, id)
	if target != "" {
		q = q.Where("invited_user_id=?", target)
	}
	res := q.Clauses(clause.Locking{Strength: "UPDATE"}).Find(&i)
	if res.Error != nil {
		return i, database.ClassifyError(ctx, res.Error)
	}
	if res.RowsAffected == 0 {
		return i, domain.ErrInvitationMissing
	}
	return i, nil
}

func (r *WorkspaceRepository) FinishInvitation(ctx context.Context, i domain.Invitation, now time.Time) error {
	db, e := r.control(ctx)
	if e != nil {
		return e
	}
	res := db.Model(&models.Invitation{}).Where("tenant_id=? AND id=? AND status='pending' AND expires_at>?", i.TenantID, i.ID, now).Update("status", i.Status)
	if res.Error != nil {
		return database.ClassifyError(ctx, res.Error)
	}
	if res.RowsAffected == 0 {
		return domain.ErrInvitationClosed
	}
	if i.Status == "revoked" {
		return nil
	}
	return inbox.InsertNotification(ctx, r.uow, models.Notification{RecipientID: string(i.InviterID), TenantID: string(i.TenantID), Type: "invitation." + i.Status, EventID: i.ID, ResourceID: i.ID, CreatedAt: now})
}

func inboxPage[T any](ctx context.Context, q *gorm.DB, p, size int) (ports.Page[T], error) {
	var out ports.Page[T]
	var n int64
	if e := q.Session(&gorm.Session{}).Count(&n).Error; e != nil {
		return out, database.ClassifyError(ctx, e)
	}
	out.Count = int(n)
	start, end := pagination.Bounds(out.Count, p, size)
	if start == end {
		return out, nil
	}
	e := q.Order("created_at DESC,id DESC").Offset(start).Limit(size).Find(&out.Items).Error
	return out, database.ClassifyError(ctx, e)
}

func (r *WorkspaceRepository) ListInvitations(ctx context.Context, a ports.UserID, w ports.TenantID, now time.Time, p, size int) (ports.Page[domain.Invitation], error) {
	db, e := r.control(ctx)
	if e != nil {
		return ports.Page[domain.Invitation]{}, e
	}
	q := db.Table("invitations")
	if w == "" {
		q = q.Where("invited_user_id=? AND status='pending' AND expires_at>?", a, now)
	} else {
		q = q.Where("tenant_id=?", w)
	}
	return inboxPage[domain.Invitation](ctx, q, p, size)
}

func (r *WorkspaceRepository) ListNotifications(ctx context.Context, a ports.UserID, read *bool, p, size int) (ports.Page[domain.Notification], error) {
	db, e := r.control(ctx)
	if e != nil {
		return ports.Page[domain.Notification]{}, e
	}
	q := db.Table("notifications").Where("recipient_id=?", a)
	if read != nil {
		q = q.Where("(read_at IS NOT NULL)=?", *read)
	}
	return inboxPage[domain.Notification](ctx, q, p, size)
}

func (r *WorkspaceRepository) MarkRead(ctx context.Context, a ports.UserID, id string, now time.Time) error {
	db, e := r.control(ctx)
	if e != nil {
		return e
	}
	q := db.Model(&models.Notification{}).Where("recipient_id=?", a)
	if id != "" {
		q = q.Where("id=?", id)
	} else {
		q = q.Where("read_at IS NULL")
	}
	res := q.Update("read_at", gorm.Expr("COALESCE(read_at, ?)", now))
	if res.Error != nil {
		return database.ClassifyError(ctx, res.Error)
	}
	if id != "" && res.RowsAffected == 0 {
		return domain.ErrNotificationMissing
	}
	return nil
}
