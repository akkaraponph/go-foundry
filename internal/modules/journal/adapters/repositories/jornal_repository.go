package repositories

import (
	"context"
	"errors"

	"golang-hexagonal-base/internal/modules/journal/domain"
	"golang-hexagonal-base/internal/modules/journal/ports"
	"golang-hexagonal-base/internal/platform/database/store"
	"golang-hexagonal-base/internal/shared/pagination"
)

var ErrEntryAlreadyExists = errors.New("journal record already exists")

// JournalRepository owns the in-memory records for the journal feature.
type JournalRepository struct {
	transactor *store.Store
	records    map[string]domain.Entry
	keys       pagination.SortedKeys[string]
}

func NewJournalRepository(shared *store.Store) ports.EntryRepository {
	return &JournalRepository{transactor: shared, records: make(map[string]domain.Entry)}
}

func (r *JournalRepository) CreateJournalEntry(ctx context.Context, record domain.Entry) error {
	return r.transactor.Write(ctx, func(tx *store.Tx) error {
		if _, exists := r.records[record.ID]; exists {
			return ErrEntryAlreadyExists
		}
		r.records[record.ID] = record
		tx.Undo(func() { delete(r.records, record.ID) })
		r.keys.Insert(record.ID)
		tx.Undo(func() { r.keys.Remove(record.ID) })
		return nil
	})
}

func (r *JournalRepository) GetJournalEntryByID(ctx context.Context, id string) (domain.Entry, error) {
	var record domain.Entry
	err := r.transactor.Read(ctx, func() error {
		var exists bool
		record, exists = r.records[id]
		if !exists {
			return ports.ErrEntryNotFound
		}
		return nil
	})
	return record, err
}

func (r *JournalRepository) ListJournalEntries(ctx context.Context, page, pageSize int) ([]domain.Entry, error) {
	var result []domain.Entry
	err := r.transactor.Read(ctx, func() error {
		result = pagination.IndexedPage(&r.keys, r.records, page, pageSize)
		return nil
	})
	return result, err
}

func (r *JournalRepository) UpdateJournalEntry(ctx context.Context, record domain.Entry) error {
	return r.transactor.Write(ctx, func(tx *store.Tx) error {
		previous, exists := r.records[record.ID]
		if !exists {
			return ports.ErrEntryNotFound
		}
		r.records[record.ID] = record
		tx.Undo(func() { r.records[record.ID] = previous })
		return nil
	})
}

func (r *JournalRepository) DeleteJournalEntry(ctx context.Context, id string) error {
	return r.transactor.Write(ctx, func(tx *store.Tx) error {
		previous, exists := r.records[id]
		if !exists {
			return ports.ErrEntryNotFound
		}
		delete(r.records, id)
		tx.Undo(func() { r.records[id] = previous })
		r.keys.Remove(id)
		tx.Undo(func() { r.keys.Insert(id) })
		return nil
	})
}
