package services

import (
	"context"

	"golang-hexagonal-base/internal/modules/core/domain"
	"golang-hexagonal-base/internal/modules/core/ports"
)

type testRepository struct {
	users     map[string]domain.User
	createErr error
	page      int
	pageSize  int
}

func newTestRepository() *testRepository { return &testRepository{users: make(map[string]domain.User)} }

func (r *testRepository) CreateUser(_ context.Context, user domain.User) error {
	if r.createErr != nil {
		return r.createErr
	}
	r.users[user.ID] = user
	return nil
}
func (r *testRepository) GetUserByID(_ context.Context, id string) (domain.User, error) {
	user, ok := r.users[id]
	if !ok {
		return domain.User{}, ports.ErrUserNotFound
	}
	return user, nil
}
func (r *testRepository) ListUsers(_ context.Context, page, pageSize int) ([]domain.User, error) {
	r.page, r.pageSize = page, pageSize
	users := make([]domain.User, 0, len(r.users))
	for _, user := range r.users {
		users = append(users, user)
	}
	return users, nil
}
