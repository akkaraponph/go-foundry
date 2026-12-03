package postgres

import (
	"context"
	"errors"
	"math"

	"golang-hexagonal-base/internal/modules/journal/domain"
	"golang-hexagonal-base/internal/modules/journal/ports"
	tenant "golang-hexagonal-base/internal/modules/tenant/domain"
	"golang-hexagonal-base/internal/platform/database"
	"golang-hexagonal-base/internal/platform/database/models"
	"golang-hexagonal-base/internal/platform/database/store"
	"golang-hexagonal-base/internal/shared/pagination"
	"golang-hexagonal-base/internal/shared/serviceopt"

	"gorm.io/gorm"
)

var _ ports.TenantEntryRepository = (*Repository)(nil)

// Repository persists tenant-scoped journal entries in PostgreSQL. It holds the
// unit of work only, so its handle always matches the service's transaction.
type Repository struct {
	uow *store.UnitOfWork
}

// NewRepository constructs a PostgreSQL journal repository.
func NewRepository(uow *store.UnitOfWork) ports.TenantEntryRepository {
	return &Repository{uow: uow}
}

// work returns the handle of the open transaction bound to tenantID. It fails
// closed: outside a transaction, or in one bound to another tenant, it never
// falls back to the unscoped root connection.
func (r *Repository) work(ctx context.Context, tenantID tenant.TenantID) (*gorm.DB, error) {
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

func (r *Repository) CreateJournalEntry(ctx context.Context, tenantID tenant.TenantID, entry domain.Entry) error {
	tx, err := r.work(ctx, tenantID)
	if err != nil {
		return err
	}
	tid := string(tenantID)
	row := models.JournalEntry{ID: entry.ID, TenantID: &tid, Title: entry.Title, Body: entry.Body, CreatedAt: entry.CreatedAt.UTC()}
	if err := tx.Create(&row).Error; err != nil {
		return database.ClassifyError(ctx, err)
	}
	return nil
}

func (r *Repository) GetJournalEntryByID(ctx context.Context, tenantID tenant.TenantID, id string) (domain.Entry, error) {
	tx, err := r.work(ctx, tenantID)
	if err != nil {
		return domain.Entry{}, err
	}
	var row models.JournalEntry
	if err := tx.Where("tenant_id = ? AND id = ?", string(tenantID), id).Take(&row).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return domain.Entry{}, ports.ErrEntryNotFound
		}
		return domain.Entry{}, database.ClassifyError(ctx, err)
	}
	return toDomain(row), nil
}

func (r *Repository) ListJournalEntries(ctx context.Context, tenantID tenant.TenantID, page, pageSize int) ([]domain.Entry, error) {
	tx, err := r.work(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	page, pageSize = pagination.Normalize(page, pageSize)
	if page-1 > math.MaxInt/pageSize {
		return []domain.Entry{}, nil
	}
	var rows []models.JournalEntry
	if err := tx.Where("tenant_id = ?", string(tenantID)).
		Order("id ASC").Offset((page - 1) * pageSize).Limit(pageSize).Find(&rows).Error; err != nil {
		return nil, database.ClassifyError(ctx, err)
	}
	out := make([]domain.Entry, 0, len(rows))
	for _, row := range rows {
		out = append(out, toDomain(row))
	}
	return out, nil
}

func (r *Repository) CountJournalEntries(ctx context.Context, tenantID tenant.TenantID) (int, error) {
	tx, err := r.work(ctx, tenantID)
	if err != nil {
		return 0, err
	}
	var count int64
	if err := tx.Model(&models.JournalEntry{}).Where("tenant_id = ?", string(tenantID)).Count(&count).Error; err != nil {
		return 0, database.ClassifyError(ctx, err)
	}
	return int(count), nil
}

func (r *Repository) UpdateJournalEntry(ctx context.Context, tenantID tenant.TenantID, entry domain.Entry) error {
	tx, err := r.work(ctx, tenantID)
	if err != nil {
		return err
	}
	res := tx.Model(&models.JournalEntry{}).
		Where("tenant_id = ? AND id = ?", string(tenantID), entry.ID).
		Updates(map[string]any{"title": entry.Title, "body": entry.Body})
	if res.Error != nil {
		return database.ClassifyError(ctx, res.Error)
	}
	if res.RowsAffected == 0 {
		return ports.ErrEntryNotFound
	}
	return nil
}

func (r *Repository) DeleteJournalEntry(ctx context.Context, tenantID tenant.TenantID, id string) error {
	tx, err := r.work(ctx, tenantID)
	if err != nil {
		return err
	}
	res := tx.Where("tenant_id = ? AND id = ?", string(tenantID), id).Delete(&models.JournalEntry{})
	if res.Error != nil {
		return database.ClassifyError(ctx, res.Error)
	}
	if res.RowsAffected == 0 {
		return ports.ErrEntryNotFound
	}
	return nil
}

func toDomain(row models.JournalEntry) domain.Entry {
	return domain.Entry{ID: row.ID, Title: row.Title, Body: row.Body, CreatedAt: row.CreatedAt.UTC()}
}
