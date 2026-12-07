package postgres

import (
	"context"
	"errors"
	"math"

	coreports "go-foundry/internal/modules/core/ports"
	"go-foundry/internal/modules/journal/domain"
	"go-foundry/internal/modules/journal/ports"
	"go-foundry/internal/platform/database"
	"go-foundry/internal/platform/database/models"
	"go-foundry/internal/platform/database/store"
	"go-foundry/internal/shared/helpers"
	"go-foundry/internal/shared/pagination"

	"gorm.io/gorm"
)

var _ ports.TenantEntryRepository = (*JournalEntryRepository)(nil)

// JournalEntryRepository persists tenant-scoped journal entries in PostgreSQL. It holds the
// unit of work only, so its handle always matches the service's transaction.
type JournalEntryRepository struct {
	uow *store.UnitOfWork
}

// NewJournalEntryRepository constructs a PostgreSQL journal repository.
func NewJournalEntryRepository(uow *store.UnitOfWork) ports.TenantEntryRepository {
	return &JournalEntryRepository{uow: uow}
}

// work returns the handle of the open transaction bound to tenantID. It fails
// closed: outside a transaction, or in one bound to another tenant, it never
// falls back to the unscoped root connection.
func (r *JournalEntryRepository) work(ctx context.Context, tenantID coreports.TenantID) (*gorm.DB, error) {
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

func (r *JournalEntryRepository) CreateJournalEntry(ctx context.Context, tenantID coreports.TenantID, entry domain.Entry) error {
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

func (r *JournalEntryRepository) GetJournalEntryByID(ctx context.Context, tenantID coreports.TenantID, id string) (domain.Entry, error) {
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

func (r *JournalEntryRepository) ListJournalEntries(ctx context.Context, tenantID coreports.TenantID, page, pageSize int) ([]domain.Entry, error) {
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

func (r *JournalEntryRepository) CountJournalEntries(ctx context.Context, tenantID coreports.TenantID) (int, error) {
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

func (r *JournalEntryRepository) UpdateJournalEntry(ctx context.Context, tenantID coreports.TenantID, entry domain.Entry) error {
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

func (r *JournalEntryRepository) DeleteJournalEntry(ctx context.Context, tenantID coreports.TenantID, id string) error {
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
