package repositories

import (
	"context"
	"errors"

	"golang-hexagonal-base/internal/modules/reading_list/domain"
	"golang-hexagonal-base/internal/modules/reading_list/ports"
	"golang-hexagonal-base/internal/platform/database/store"
	"golang-hexagonal-base/internal/shared/pagination"
)

var ErrItemAlreadyExists = errors.New("readinglist record already exists")

// ReadingListRepository owns the in-memory records for the readinglist feature.
type ReadingListRepository struct {
	transactor *store.Store
	records    map[string]domain.Item
	keys       pagination.SortedKeys[string]
}

func NewReadingListRepository(shared *store.Store) ports.ItemRepository {
	return &ReadingListRepository{transactor: shared, records: make(map[string]domain.Item)}
}

func (r *ReadingListRepository) CreateReadingListItem(ctx context.Context, record domain.Item) error {
	return r.transactor.Write(ctx, func(tx *store.Tx) error {
		if _, exists := r.records[record.ID]; exists {
			return ErrItemAlreadyExists
		}
		r.records[record.ID] = record
		tx.Undo(func() { delete(r.records, record.ID) })
		r.keys.Insert(record.ID)
		tx.Undo(func() { r.keys.Remove(record.ID) })
		return nil
	})
}

func (r *ReadingListRepository) GetReadingListItemByID(ctx context.Context, id string) (domain.Item, error) {
	var record domain.Item
	err := r.transactor.Read(ctx, func() error {
		var exists bool
		record, exists = r.records[id]
		if !exists {
			return domain.ErrItemNotFound
		}
		return nil
	})
	return record, err
}

func (r *ReadingListRepository) ListReadingListItems(ctx context.Context, page, pageSize int) ([]domain.Item, error) {
	var result []domain.Item
	err := r.transactor.Read(ctx, func() error {
		result = pagination.IndexedPage(&r.keys, r.records, page, pageSize)
		return nil
	})
	return result, err
}

func (r *ReadingListRepository) UpdateReadingListItem(ctx context.Context, record domain.Item) error {
	return r.transactor.Write(ctx, func(tx *store.Tx) error {
		previous, exists := r.records[record.ID]
		if !exists {
			return domain.ErrItemNotFound
		}
		r.records[record.ID] = record
		tx.Undo(func() { r.records[record.ID] = previous })
		return nil
	})
}

func (r *ReadingListRepository) DeleteReadingListItem(ctx context.Context, id string) error {
	return r.transactor.Write(ctx, func(tx *store.Tx) error {
		previous, exists := r.records[id]
		if !exists {
			return domain.ErrItemNotFound
		}
		delete(r.records, id)
		tx.Undo(func() { r.records[id] = previous })
		r.keys.Remove(id)
		tx.Undo(func() { r.keys.Insert(id) })
		return nil
	})
}
