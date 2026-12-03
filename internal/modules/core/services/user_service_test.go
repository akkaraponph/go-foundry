package services

import (
	"context"
	"errors"
	"testing"

	"golang-hexagonal-base/internal/modules/core/domain"
	"golang-hexagonal-base/internal/modules/core/ports"
	"golang-hexagonal-base/internal/shared/pagination"
)

func TestCreateGetAndListUser(t *testing.T) {
	repo := newTestRepository()
	service := NewUserService(repo).(*UserService)
	service.newID = func() (string, error) { return "user-1", nil }

	created, err := service.CreateUser(context.Background(), ports.CreateUserInput{Name: "Ada", Email: "ada@example.com"}).Get()
	if err != nil {
		t.Fatal(err)
	}
	got, err := service.GetUserByID(context.Background(), " "+created.ID+" ").Get()
	if err != nil || got.Email != created.Email {
		t.Fatalf("GetByID() = (%+v, %v), want created user", got, err)
	}
	users, err := service.ListUsers(context.Background(), 0, 1000).Get()
	if err != nil || len(users) != 1 {
		t.Fatalf("List() = (%d users, %v), want 1 user", len(users), err)
	}
	if repo.page != 1 || repo.pageSize != pagination.MaxPageSize {
		t.Fatalf("pagination = (%d, %d), want (1, %d)", repo.page, repo.pageSize, pagination.MaxPageSize)
	}
}

func TestCreateRejectsInvalidUser(t *testing.T) {
	service := NewUserService(newTestRepository())
	result := service.CreateUser(context.Background(), ports.CreateUserInput{Email: "ada@example.com"})
	if !result.IsError() || !errors.Is(result.Error(), domain.ErrInvalidUser) {
		t.Fatalf("Create() error = %v, want %v", result.Error(), domain.ErrInvalidUser)
	}
}

func TestGetByIDPreservesNotFoundError(t *testing.T) {
	service := NewUserService(newTestRepository())
	result := service.GetUserByID(context.Background(), "missing-user")
	if !result.IsError() || !errors.Is(result.Error(), ports.ErrUserNotFound) {
		t.Fatalf("GetByID() error = %v, want %v", result.Error(), ports.ErrUserNotFound)
	}
}

type recordingPublisher struct {
	ids []string
	err error
}

func (p *recordingPublisher) PublishUserCreated(_ context.Context, id string) error {
	p.ids = append(p.ids, id)
	return p.err
}

func TestCreatePublishesOnlyAfterSuccessfulWrite(t *testing.T) {
	repo := newTestRepository()
	publisher := &recordingPublisher{}
	service := NewUserServiceWithPublisher(repo, publisher).(*UserService)
	service.newID = func() (string, error) { return "user-1", nil }

	created, err := service.CreateUser(context.Background(), ports.CreateUserInput{Name: "Ada", Email: "ada@example.com"}).Get()
	if err != nil || created.ID != "user-1" || len(publisher.ids) != 1 || publisher.ids[0] != created.ID {
		t.Fatalf("created=%+v err=%v published=%v", created, err, publisher.ids)
	}
	if _, ok := repo.users[created.ID]; !ok {
		t.Fatal("event published without a stored user")
	}

	_, err = service.CreateUser(context.Background(), ports.CreateUserInput{Email: "invalid@example.com"}).Get()
	if !errors.Is(err, domain.ErrInvalidUser) || len(publisher.ids) != 1 {
		t.Fatalf("invalid create err=%v published=%v", err, publisher.ids)
	}
	repo.createErr = errors.New("storage failed")
	_, err = service.CreateUser(context.Background(), ports.CreateUserInput{Name: "Bob", Email: "bob@example.com"}).Get()
	if !errors.Is(err, repo.createErr) || len(publisher.ids) != 1 {
		t.Fatalf("failed write err=%v published=%v", err, publisher.ids)
	}
}

func TestPublicationFailureDoesNotReverseCreate(t *testing.T) {
	repo := newTestRepository()
	publisher := &recordingPublisher{err: errors.New("bus closed")}
	service := NewUserServiceWithPublisher(repo, publisher).(*UserService)
	service.newID = func() (string, error) { return "user-1", nil }

	created, err := service.CreateUser(context.Background(), ports.CreateUserInput{Name: "Ada", Email: "ada@example.com"}).Get()
	if err != nil || created.ID != "user-1" || len(repo.users) != 1 || len(publisher.ids) != 1 {
		t.Fatalf("created=%+v err=%v users=%d published=%v", created, err, len(repo.users), publisher.ids)
	}
}
