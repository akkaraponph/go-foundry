//go:build integration

package integration_test

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"

	userpg "golang-hexagonal-base/internal/modules/core/adapters/postgres"
	"golang-hexagonal-base/internal/modules/core/domain"
	"golang-hexagonal-base/internal/modules/core/ports"
	coreservices "golang-hexagonal-base/internal/modules/core/services"
	"golang-hexagonal-base/internal/platform/database/store"
	"golang-hexagonal-base/internal/shared/serviceopt"
)

// committedPublisher records each publication together with whether the user
// row was already committed and visible to an independent session.
type committedPublisher struct {
	env       testDBEnv
	err       error
	mu        sync.Mutex
	ids       []string
	committed []bool
}

func (p *committedPublisher) PublishUserCreated(ctx context.Context, id string) error {
	var n int64
	// MigratorDB is a different pool, so it sees only committed data.
	visible := p.env.MigratorDB.WithContext(ctx).Raw("SELECT count(*) FROM users WHERE id = ?", id).Scan(&n).Error == nil && n == 1
	p.mu.Lock()
	defer p.mu.Unlock()
	p.ids = append(p.ids, id)
	p.committed = append(p.committed, visible)
	return p.err
}

func newUserService(t *testing.T, env testDBEnv, pub ports.UserCreatedPublisher) ports.UserService {
	t.Helper()
	uow := store.NewUnitOfWork(env.RuntimeDB)
	var seq atomic.Int64
	ids := serviceopt.WithIDGenerator(func() string { return fmt.Sprintf("user-%d", seq.Add(1)) })
	if pub == nil {
		return coreservices.NewUserService(userpg.NewUserRepository(uow), uow, ids)
	}
	return coreservices.NewUserServiceWithPublisher(userpg.NewUserRepository(uow), uow, pub, ids)
}

func TestUserServiceCreateGetListAndValidation(t *testing.T) {
	env := newIsolatedDB(t, true)
	ctx := t.Context()
	svc := newUserService(t, env, nil)

	created, err := svc.CreateUser(ctx, ports.CreateUserInput{Name: " Ada ", Email: "Ada@Example.com"}).Get()
	if err != nil || created.ID != "user-1" || created.Name != "Ada" {
		t.Fatalf("CreateUser = (%+v, %v)", created, err)
	}
	got, err := svc.GetUserByID(ctx, " "+created.ID+" ").Get()
	if err != nil || got.Email != created.Email {
		t.Fatalf("GetUserByID = (%+v, %v)", got, err)
	}
	if _, err := svc.GetUserByID(ctx, " ").Get(); !errors.Is(err, domain.ErrInvalidUserID) {
		t.Fatalf("blank id: %v", err)
	}
	if _, err := svc.GetUserByID(ctx, "missing").Get(); !errors.Is(err, ports.ErrUserNotFound) {
		t.Fatalf("missing user: %v", err)
	}
	if _, err := svc.CreateUser(ctx, ports.CreateUserInput{Email: "ada2@example.com"}).Get(); !errors.Is(err, domain.ErrInvalidUser) {
		t.Fatalf("invalid user: %v", err)
	}
	users, err := svc.ListUsers(ctx, 0, 100000).Get()
	if err != nil || len(users) != 1 {
		t.Fatalf("ListUsers = (%d users, %v)", len(users), err)
	}

	// Committed data survives constructing a new service on a new pool.
	again := newUserService(t, env, nil)
	if got, err := again.GetUserByID(ctx, created.ID).Get(); err != nil || got.Name != "Ada" {
		t.Fatalf("after reconstruction = (%+v, %v)", got, err)
	}
}

func TestUserServiceConcurrentCaseInsensitiveEmailUniqueness(t *testing.T) {
	env := newIsolatedDB(t, true)
	svc := newUserService(t, env, nil)

	emails := []string{"race@example.com", "RACE@example.com", "Race@Example.Com", "rAcE@eXaMpLe.CoM"}
	const attempts = 16
	var (
		wg      sync.WaitGroup
		created atomic.Int32
		taken   atomic.Int32
		other   atomic.Pointer[error]
	)
	for i := range attempts {
		wg.Go(func() {
			_, err := svc.CreateUser(t.Context(), ports.CreateUserInput{Name: "Racer", Email: emails[i%len(emails)]}).Get()
			switch {
			case err == nil:
				created.Add(1)
			case errors.Is(err, ports.ErrEmailTaken):
				taken.Add(1)
			default:
				other.Store(&err)
			}
		})
	}
	wg.Wait()
	if p := other.Load(); p != nil {
		t.Fatalf("unexpected error: %v", *p)
	}
	if created.Load() != 1 || taken.Load() != attempts-1 {
		t.Fatalf("created=%d taken=%d, want 1 and %d", created.Load(), taken.Load(), attempts-1)
	}
	if got := countRows(t, env, "users"); got != 1 {
		t.Fatalf("users = %d, want 1", got)
	}
}

func TestUserServicePublishesOnlyAfterCommit(t *testing.T) {
	env := newIsolatedDB(t, true)
	pub := &committedPublisher{env: env}
	svc := newUserService(t, env, pub)

	created, err := svc.CreateUser(t.Context(), ports.CreateUserInput{Name: "Ada", Email: "ada@example.com"}).Get()
	if err != nil {
		t.Fatal(err)
	}
	if len(pub.ids) != 1 || pub.ids[0] != created.ID || !pub.committed[0] {
		t.Fatalf("published=%v committed=%v, want one publication after the row committed", pub.ids, pub.committed)
	}

	// No publication for validation failures or a rolled-back duplicate.
	if _, err := svc.CreateUser(t.Context(), ports.CreateUserInput{Email: "x@example.com"}).Get(); !errors.Is(err, domain.ErrInvalidUser) {
		t.Fatalf("invalid create: %v", err)
	}
	if _, err := svc.CreateUser(t.Context(), ports.CreateUserInput{Name: "Dup", Email: "ADA@example.com"}).Get(); !errors.Is(err, ports.ErrEmailTaken) {
		t.Fatalf("duplicate create: %v", err)
	}
	if len(pub.ids) != 1 {
		t.Fatalf("published after failed creates = %v, want 1", pub.ids)
	}
}

func TestUserServicePublicationFailureKeepsCommittedUser(t *testing.T) {
	env := newIsolatedDB(t, true)
	pub := &committedPublisher{env: env, err: errors.New("bus closed")}
	svc := newUserService(t, env, pub)

	created, err := svc.CreateUser(t.Context(), ports.CreateUserInput{Name: "Ada", Email: "ada@example.com"}).Get()
	if err != nil || created.ID == "" {
		t.Fatalf("CreateUser with failing publisher = (%+v, %v), want success", created, err)
	}
	if got := countRows(t, env, "users"); got != 1 || len(pub.ids) != 1 {
		t.Fatalf("users=%d publications=%d, want 1 and 1", got, len(pub.ids))
	}
}
