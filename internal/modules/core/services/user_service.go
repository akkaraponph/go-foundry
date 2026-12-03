package services

import (
	"context"
	"log/slog"
	"strings"
	"time"

	"go-foundry/internal/modules/core/domain"
	"go-foundry/internal/modules/core/domain/events"
	"go-foundry/internal/modules/core/ports"
	"go-foundry/internal/platform/database/store"
	"go-foundry/internal/shared/helpers"
	"go-foundry/internal/shared/pagination"

	"github.com/samber/mo"
)

// publishTimeout bounds post-commit event publication.
const publishTimeout = 5 * time.Second

// UserService implements the user use cases. It owns each use case's
// transaction through the PostgreSQL unit of work.
type UserService struct {
	repo   ports.UserRepository
	outbox ports.UserCreatedOutboxRepository
	uow    *store.UnitOfWork
	events ports.UserCreatedPublisher
	logger *slog.Logger
}

// NewUserService constructs the service with its user repository and unit of work.
func NewUserService(repo ports.UserRepository, uow *store.UnitOfWork) ports.UserService {
	return &UserService{repo: repo, uow: uow}
}

// NewUserServiceWithPublisher constructs a service that publishes user.created.v1
// after the creating transaction commits.
func NewUserServiceWithPublisher(repo ports.UserRepository, uow *store.UnitOfWork, events ports.UserCreatedPublisher, logger *slog.Logger) ports.UserService {
	return NewUserServiceWithOutboxPublisher(repo, nil, uow, events, logger)
}

// NewUserServiceWithOutboxPublisher persists user.created.v1 atomically with
// the user before retaining the existing best-effort post-commit observer.
func NewUserServiceWithOutboxPublisher(repo ports.UserRepository, outbox ports.UserCreatedOutboxRepository, uow *store.UnitOfWork, eventsPublisher ports.UserCreatedPublisher, logger *slog.Logger) ports.UserService {
	if logger == nil {
		logger = helpers.WithLogger()
	}
	return &UserService{repo: repo, outbox: outbox, uow: uow, events: eventsPublisher, logger: logger}
}

func (s *UserService) CreateUser(ctx context.Context, input ports.CreateUserInput) mo.Result[domain.User] {
	if err := ctx.Err(); err != nil {
		return mo.Err[domain.User](err)
	}
	user, err := domain.NewUser(helpers.WithIDGenerator(), input.Name, input.Email, helpers.WithClock())
	if err != nil {
		return mo.Err[domain.User](err)
	}
	var outboxEvent events.UserCreatedOutbox
	if s.outbox != nil {
		outboxEvent = events.UserCreatedOutbox{
			EventID: helpers.WithIDGenerator(), UserID: user.ID, OccurredAt: user.CreatedAt,
		}
	}
	if err := store.Retry(ctx, func(attemptCtx context.Context) error {
		return s.uow.UnitOfWork(attemptCtx, func(txCtx context.Context) error {
			if err := s.repo.CreateUser(txCtx, user); err != nil {
				return err
			}
			if s.outbox != nil {
				return s.outbox.CreateUserCreatedOutbox(txCtx, outboxEvent)
			}
			return nil
		})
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
			s.logger.ErrorContext(ctx, "user creation event was not published", "user_id", user.ID, "error", err)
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
