package todo

import (
	"context"
	"errors"

	"golang-hexagonal-base/internal/adapters/repositories/store"
	"golang-hexagonal-base/internal/core/domain"
	"golang-hexagonal-base/internal/core/ports"
	"golang-hexagonal-base/internal/shared/pagination"
)

var ErrTodoAlreadyExists = errors.New("todo record already exists")

var _ ports.TodoRepository = (*TodoRepository)(nil)

// TodoRepository owns the in-memory records for the todo feature.
type TodoRepository struct {
	transactor *store.Store
	records    map[string]domain.Todo
	keys       pagination.SortedKeys[string]
}

func NewTodoRepository(shared *store.Store) ports.TodoRepository {
	return &TodoRepository{transactor: shared, records: make(map[string]domain.Todo)}
}

func (r *TodoRepository) Create(ctx context.Context, record domain.Todo) error {
	return r.transactor.Write(ctx, func(tx *store.Tx) error {
		if _, exists := r.records[record.ID]; exists {
			return ErrTodoAlreadyExists
		}
		r.records[record.ID] = record
		tx.Undo(func() { delete(r.records, record.ID) })
		r.keys.Insert(record.ID)
		tx.Undo(func() { r.keys.Remove(record.ID) })
		return nil
	})
}

func (r *TodoRepository) GetByID(ctx context.Context, id string) (domain.Todo, error) {
	var record domain.Todo
	err := r.transactor.Read(ctx, func() error {
		var exists bool
		record, exists = r.records[id]
		if !exists {
			return ports.ErrTodoNotFound
		}
		return nil
	})
	return record, err
}

func (r *TodoRepository) List(ctx context.Context, page, pageSize int) ([]domain.Todo, error) {
	var result []domain.Todo
	err := r.transactor.Read(ctx, func() error {
		result = pagination.IndexedPage(&r.keys, r.records, page, pageSize)
		return nil
	})
	return result, err
}

func (r *TodoRepository) Update(ctx context.Context, record domain.Todo) error {
	return r.transactor.Write(ctx, func(tx *store.Tx) error {
		previous, exists := r.records[record.ID]
		if !exists {
			return ports.ErrTodoNotFound
		}
		r.records[record.ID] = record
		tx.Undo(func() { r.records[record.ID] = previous })
		return nil
	})
}

func (r *TodoRepository) Delete(ctx context.Context, id string) error {
	return r.transactor.Write(ctx, func(tx *store.Tx) error {
		previous, exists := r.records[id]
		if !exists {
			return ports.ErrTodoNotFound
		}
		delete(r.records, id)
		tx.Undo(func() { r.records[id] = previous })
		r.keys.Remove(id)
		tx.Undo(func() { r.keys.Insert(id) })
		return nil
	})
}
