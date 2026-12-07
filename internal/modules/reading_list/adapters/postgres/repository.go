package postgres

import (
	"context"
	"errors"

	coreports "go-foundry/internal/modules/core/ports"
	"go-foundry/internal/modules/reading_list/domain"
	"go-foundry/internal/modules/reading_list/ports"
	"go-foundry/internal/platform/database"
	"go-foundry/internal/platform/database/models"
	"go-foundry/internal/platform/database/store"
	"go-foundry/internal/shared/helpers"

	"gorm.io/gorm"
)

var _ ports.TenantItemRepository = (*ReadingListRepository)(nil)

// ReadingListRepository persists tenant-scoped reading list items in PostgreSQL.
// Queries include the tenant ID as a filter.
type ReadingListRepository struct {
	uow *store.UnitOfWork
}

// NewReadingListRepository constructs a PostgreSQL reading list repository bound to uow's database
// handle, so it always joins the transaction uow.UnitOfWork opened.
func NewReadingListRepository(uow *store.UnitOfWork) ports.TenantItemRepository {
	return &ReadingListRepository{uow: uow}
}

// work returns the handle of the open transaction bound to tenantID. It fails
// closed: outside a transaction, or in one bound to another tenant, it never
// falls back to the unscoped root connection.
func (r *ReadingListRepository) work(ctx context.Context, tenantID coreports.TenantID) (*gorm.DB, error) {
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

func (r *ReadingListRepository) CreateReadingListItem(ctx context.Context, tenantID coreports.TenantID, item domain.Item) error {
	tx, err := r.work(ctx, tenantID)
	if err != nil {
		return err
	}
	tid := string(tenantID)
	row := models.ReadingListItem{
		ID:        item.ID,
		TenantID:  &tid,
		Title:     item.Title,
		URL:       item.URL,
		Read:      item.Read,
		CreatedAt: item.CreatedAt.UTC(),
	}
	if err := tx.Create(&row).Error; err != nil {
		return database.ClassifyError(ctx, err)
	}
	return nil
}

func (r *ReadingListRepository) GetReadingListItemByID(ctx context.Context, tenantID coreports.TenantID, id string) (domain.Item, error) {
	tx, err := r.work(ctx, tenantID)
	if err != nil {
		return domain.Item{}, err
	}
	var row models.ReadingListItem
	if err := tx.
		Select("id", "tenant_id", "title", "url", "read", "created_at").
		Where("tenant_id = ? AND id = ?", string(tenantID), id).
		Take(&row).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return domain.Item{}, domain.ErrItemNotFound
		}
		return domain.Item{}, database.ClassifyError(ctx, err)
	}
	return toDomainItem(row), nil
}

func (r *ReadingListRepository) ListReadingListItems(ctx context.Context, tenantID coreports.TenantID, page, pageSize int) ([]domain.Item, error) {
	tx, err := r.work(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	offset := (page - 1) * pageSize
	var rows []models.ReadingListItem
	if err := tx.
		Select("id", "tenant_id", "title", "url", "read", "created_at").
		Where("tenant_id = ?", string(tenantID)).
		Order("id ASC").
		Limit(pageSize).
		Offset(offset).
		Find(&rows).Error; err != nil {
		return nil, database.ClassifyError(ctx, err)
	}
	items := make([]domain.Item, 0, len(rows))
	for _, row := range rows {
		items = append(items, toDomainItem(row))
	}
	return items, nil
}

func (r *ReadingListRepository) CountReadingListItems(ctx context.Context, tenantID coreports.TenantID) (int, error) {
	tx, err := r.work(ctx, tenantID)
	if err != nil {
		return 0, err
	}
	var count int64
	if err := tx.Model(&models.ReadingListItem{}).
		Where("tenant_id = ?", string(tenantID)).
		Count(&count).Error; err != nil {
		return 0, database.ClassifyError(ctx, err)
	}
	return int(count), nil
}

func (r *ReadingListRepository) UpdateReadingListItem(ctx context.Context, tenantID coreports.TenantID, item domain.Item) error {
	tx, err := r.work(ctx, tenantID)
	if err != nil {
		return err
	}
	res := tx.Model(&models.ReadingListItem{}).
		Where("tenant_id = ? AND id = ?", string(tenantID), item.ID).
		Updates(map[string]any{
			"title": item.Title,
			"url":   item.URL,
			"read":  item.Read,
		})
	if res.Error != nil {
		return database.ClassifyError(ctx, res.Error)
	}
	if res.RowsAffected == 0 {
		return domain.ErrItemNotFound
	}
	return nil
}

func (r *ReadingListRepository) DeleteReadingListItem(ctx context.Context, tenantID coreports.TenantID, id string) error {
	tx, err := r.work(ctx, tenantID)
	if err != nil {
		return err
	}
	res := tx.Where("tenant_id = ? AND id = ?", string(tenantID), id).Delete(&models.ReadingListItem{})
	if res.Error != nil {
		return database.ClassifyError(ctx, res.Error)
	}
	if res.RowsAffected == 0 {
		return domain.ErrItemNotFound
	}
	return nil
}

func toDomainItem(row models.ReadingListItem) domain.Item {
	return domain.Item{
		ID:        row.ID,
		Title:     row.Title,
		URL:       row.URL,
		Read:      row.Read,
		CreatedAt: row.CreatedAt.UTC(),
	}
}
