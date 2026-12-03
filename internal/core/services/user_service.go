package services

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"golang-hexagonal-base/internal/core/domain"
	"golang-hexagonal-base/internal/core/ports"
	"golang-hexagonal-base/internal/shared/pagination"

	"github.com/samber/mo"
)

var _ ports.UserService = (*UserService)(nil)

// UserService implements the user use cases.
type UserService struct {
	repo   ports.UserRepository
	events ports.UserCreatedPublisher
	now    func() time.Time
	newID  func() (string, error)
}

// NewUserService constructs the service with its user repository.
func NewUserService(repo ports.UserRepository) ports.UserService {
	return &UserService{repo: repo, now: time.Now, newID: randomID}
}

// NewUserServiceWithPublisher constructs a service that publishes after a successful write.
func NewUserServiceWithPublisher(repo ports.UserRepository, events ports.UserCreatedPublisher) ports.UserService {
	return &UserService{repo: repo, events: events, now: time.Now, newID: randomID}
}

func (s *UserService) Create(ctx context.Context, input ports.CreateUserInput) mo.Result[domain.User] {
	if err := ctx.Err(); err != nil {
		return mo.Err[domain.User](err)
	}
	id, err := s.newID()
	if err != nil {
		return mo.Err[domain.User](fmt.Errorf("generate user id: %w", err))
	}
	user, err := domain.NewUser(id, input.Name, input.Email, s.now())
	if err != nil {
		return mo.Err[domain.User](err)
	}
	if err := s.repo.Create(ctx, user); err != nil {
		return mo.Err[domain.User](err)
	}
	// The repository write has completed. Publication is best effort and cannot
	// turn the successful write into a retryable create failure.
	if s.events != nil {
		if err := s.events.PublishUserCreated(ctx, user.ID); err != nil {
			slog.ErrorContext(ctx, "user creation event was not published", "user_id", user.ID, "error", err)
		}
	}
	return mo.Ok(user)
}

func (s *UserService) GetByID(ctx context.Context, id string) mo.Result[domain.User] {
	if err := ctx.Err(); err != nil {
		return mo.Err[domain.User](err)
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return mo.Err[domain.User](domain.ErrInvalidUserID)
	}
	return mo.TupleToResult(s.repo.GetByID(ctx, id))
}

func (s *UserService) List(ctx context.Context, page, pageSize int) mo.Result[[]domain.User] {
	if err := ctx.Err(); err != nil {
		return mo.Err[[]domain.User](err)
	}
	page, pageSize = pagination.Normalize(page, pageSize)
	return mo.TupleToResult(s.repo.List(ctx, page, pageSize))
}

func randomID() (string, error) {
	var id [16]byte
	if _, err := rand.Read(id[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(id[:]), nil
}
