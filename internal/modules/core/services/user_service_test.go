package services

import (
	"context"
	"errors"
	"testing"

	"go-foundry/internal/modules/core/domain"
)

type userRepositoryStub struct {
	getCalls int
	getErr   error
}

func (r *userRepositoryStub) CreateUser(context.Context, domain.User) error { return nil }

func (r *userRepositoryStub) GetUserByID(context.Context, string) (domain.User, error) {
	r.getCalls++
	return domain.User{}, r.getErr
}

func (r *userRepositoryStub) ListUsers(context.Context, int, int) ([]domain.User, error) {
	return nil, nil
}

func TestGetUserByIDPreservesCancellation(t *testing.T) {
	repo := &userRepositoryStub{}
	svc := NewUserService(repo, nil)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	_, err := svc.GetUserByID(ctx, "user-1").Get()
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("GetUserByID() error = %v, want context.Canceled", err)
	}
	if repo.getCalls != 0 {
		t.Fatalf("repository calls = %d, want 0 for canceled context", repo.getCalls)
	}
}

func TestGetUserByIDPreservesRepositoryError(t *testing.T) {
	want := errors.New("repository unavailable")
	repo := &userRepositoryStub{getErr: want}
	svc := NewUserService(repo, nil)

	_, err := svc.GetUserByID(t.Context(), "user-1").Get()
	if !errors.Is(err, want) {
		t.Fatalf("GetUserByID() error = %v, want wrapped %v", err, want)
	}
	if repo.getCalls != 1 {
		t.Fatalf("repository calls = %d, want 1", repo.getCalls)
	}
}
