package services

import (
	"context"
	"strings"
	"time"

	"golang-hexagonal-base/internal/modules/core/domain"
	"golang-hexagonal-base/internal/modules/core/ports"
	"golang-hexagonal-base/internal/platform/database/store"
	"golang-hexagonal-base/internal/shared/pagination"
	"golang-hexagonal-base/internal/shared/serviceopt"

	"github.com/samber/mo"
)

// publishTimeout bounds post-commit event publication.
const publishTimeout = 5 * time.Second

// UserService implements the user use cases. It owns each use case's
// transaction through the PostgreSQL unit of work.
type UserService struct {
	repo   ports.UserRepository
	uow    *store.UnitOfWork
	events ports.UserCreatedPublisher
	deps   serviceopt.Deps
}

// NewUserService constructs the service with its user repository and unit of work.
func NewUserService(repo ports.UserRepository, uow *store.UnitOfWork, opts ...serviceopt.Option) ports.UserService {
	return &UserService{repo: repo, uow: uow, deps: serviceopt.Apply(opts...)}
}

// NewUserServiceWithPublisher constructs a service that publishes user.created.v1
// after the creating transaction commits.
func NewUserServiceWithPublisher(repo ports.UserRepository, uow *store.UnitOfWork, events ports.UserCreatedPublisher, opts ...serviceopt.Option) ports.UserService {
	return &UserService{repo: repo, uow: uow, events: events, deps: serviceopt.Apply(opts...)}
}

func (s *UserService) CreateUser(ctx context.Context, input ports.CreateUserInput) mo.Result[domain.User] {
	if err := ctx.Err(); err != nil {
		return mo.Err[domain.User](err)
	}
	user, err := domain.NewUser(s.deps.NewID(), input.Name, input.Email, s.deps.Now())
	if err != nil {
		return mo.Err[domain.User](err)
	}
	if err := s.uow.UnitOfWork(ctx, func(txCtx context.Context) error {
		return s.repo.CreateUser(txCtx, user)
	}); err != nil {
		return mo.Err[domain.User](err)
	}
	// The transaction has committed. Publication happens outside it, is best
	// effort, and cannot turn the committed write into a retryable failure.
	// It no longer depends on the request staying alive.
	if s.events != nil {
		pubCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), publishTimeout)
		defer cancel()
		if err := s.events.PublishUserCreated(pubCtx, user.ID); err != nil {
			s.deps.Logger.ErrorContext(ctx, "user creation event was not published", "user_id", user.ID, "error", err)
		}
	}
	return mo.Ok(user)
}

func (s *UserService) GetUserByID(ctx context.Context, id string) mo.Result[domain.User] {
	if err := ctx.Err(); err != nil {
		return mo.Err[domain.User](err)
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return mo.Err[domain.User](domain.ErrInvalidUserID)
	}
	return mo.TupleToResult(s.repo.GetUserByID(ctx, id))
}

func (s *UserService) ListUsers(ctx context.Context, page, pageSize int) mo.Result[[]domain.User] {
	if err := ctx.Err(); err != nil {
		return mo.Err[[]domain.User](err)
	}
	page, pageSize = pagination.Normalize(page, pageSize)
	return mo.TupleToResult(s.repo.ListUsers(ctx, page, pageSize))
}
