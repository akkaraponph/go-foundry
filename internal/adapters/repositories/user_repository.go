package repositories

import (
	"context"
	"strings"

	"golang-hexagonal-base/internal/adapters/repositories/store"
	"golang-hexagonal-base/internal/core/domain"
	"golang-hexagonal-base/internal/core/ports"
	"golang-hexagonal-base/internal/shared/pagination"
)

var _ ports.UserRepository = (*UserRepository)(nil)

// UserRepository owns users and their case-insensitive email index.
type UserRepository struct {
	transactor *store.Store
	emails     map[string]string
	users      map[string]domain.User
	keys       pagination.SortedKeys[string]
}

func NewUserRepository() ports.UserRepository { return NewUserRepositoryIn(store.NewStore()) }

func NewUserRepositoryIn(shared *store.Store) ports.UserRepository {
	return &UserRepository{transactor: shared, emails: make(map[string]string), users: make(map[string]domain.User)}
}

func (r *UserRepository) Create(ctx context.Context, user domain.User) error {
	return r.transactor.Write(ctx, func(tx *store.Tx) error {
		email := strings.ToLower(user.Email)
		if _, exists := r.emails[email]; exists {
			return ports.ErrEmailTaken
		}
		if _, exists := r.users[user.ID]; exists {
			return ports.ErrEmailTaken
		}
		r.emails[email] = user.ID
		tx.Undo(func() { delete(r.emails, email) })
		r.users[user.ID] = user
		tx.Undo(func() { delete(r.users, user.ID) })
		r.keys.Insert(user.ID)
		tx.Undo(func() { r.keys.Remove(user.ID) })
		return nil
	})
}

func (r *UserRepository) GetByID(ctx context.Context, id string) (domain.User, error) {
	var user domain.User
	err := r.transactor.Read(ctx, func() error {
		var exists bool
		user, exists = r.users[id]
		if !exists {
			return ports.ErrUserNotFound
		}
		return nil
	})
	return user, err
}

func (r *UserRepository) List(ctx context.Context, page, pageSize int) ([]domain.User, error) {
	var result []domain.User
	err := r.transactor.Read(ctx, func() error {
		result = pagination.IndexedPage(&r.keys, r.users, page, pageSize)
		return nil
	})
	return result, err
}
