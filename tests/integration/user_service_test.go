//go:build integration

package integration_test

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"sync/atomic"
	"testing"

	userpg "go-foundry/internal/modules/core/adapters/postgres"
	"go-foundry/internal/modules/core/domain"
	"go-foundry/internal/modules/core/ports"
	coreservices "go-foundry/internal/modules/core/services"
	"go-foundry/internal/platform/database/store"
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
	return coreservices.NewUserServiceWithOutboxPublisher(
		userpg.NewUserRepository(uow), userpg.NewOutboxRepository(uow), uow, pub, nil,
	)
}

func TestUserServiceCreateGetListAndValidation(t *testing.T) {
	env := newIsolatedDB(t, true)
	ctx := t.Context()
	svc := newUserService(t, env, nil)

	created, err := svc.CreateUser(ctx, ports.CreateUserInput{Name: " Ada ", Email: "Ada@Example.com"}).Get()
	if err != nil || created.ID == "" || created.Name != "Ada" {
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
	if got := countRows(t, env, "outbox_events"); got != 1 {
		t.Fatalf("outbox_events = %d, want 1", got)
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
	var outbox struct {
		EventID   string `gorm:"column:event_id"`
		EventType string `gorm:"column:event_type"`
		Payload   string `gorm:"column:payload"`
	}
	if err := env.MigratorDB.WithContext(t.Context()).Raw(
		`SELECT event_id, event_type, payload::text AS payload FROM outbox_events WHERE payload->>'user_id' = ?`, created.ID,
	).Scan(&outbox).Error; err != nil {
		t.Fatal(err)
	}
	var payload map[string]string
	if err := json.Unmarshal([]byte(outbox.Payload), &payload); err != nil {
		t.Fatalf("decode outbox payload %q: %v", outbox.Payload, err)
	}
	if outbox.EventID == "" || outbox.EventType != "user.created.v1" || len(payload) != 1 || payload["user_id"] != created.ID {
		t.Fatalf("outbox event = %+v, want stable ID, user.created.v1, and only user_id", outbox)
	}
	var privilege struct {
		CanInsert bool `gorm:"column:can_insert"`
		CanSelect bool `gorm:"column:can_select"`
		CanUpdate bool `gorm:"column:can_update"`
		CanDelete bool `gorm:"column:can_delete"`
	}
	if err := env.RuntimeDB.WithContext(t.Context()).Raw(`
		SELECT has_table_privilege(current_user, 'public.outbox_events', 'INSERT') AS can_insert,
		       has_table_privilege(current_user, 'public.outbox_events', 'SELECT') AS can_select,
		       has_table_privilege(current_user, 'public.outbox_events', 'UPDATE') AS can_update,
		       has_table_privilege(current_user, 'public.outbox_events', 'DELETE') AS can_delete
	`).Scan(&privilege).Error; err != nil {
		t.Fatal(err)
	}
	if !privilege.CanInsert || privilege.CanSelect || privilege.CanUpdate || privilege.CanDelete {
		t.Fatalf("runtime outbox privileges = %+v, want INSERT only", privilege)
	}
}

func TestUserServiceRetriesCommitSerializationFailureWithoutDuplicatePublish(t *testing.T) {
	env := newIsolatedDB(t, true)
	if err := env.MigratorDB.WithContext(t.Context()).Exec(`CREATE SEQUENCE user_commit_retry_attempt`).Error; err != nil {
		t.Fatal(err)
	}
	if err := env.MigratorDB.WithContext(t.Context()).Exec(`
		CREATE FUNCTION fail_first_user_commit() RETURNS trigger
		LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, public AS $$
		BEGIN
			IF nextval('public.user_commit_retry_attempt') = 1 THEN
				RAISE EXCEPTION 'injected commit serialization failure' USING ERRCODE = '40001';
			END IF;
			RETURN NULL;
		END $$
	`).Error; err != nil {
		t.Fatal(err)
	}
	if err := env.MigratorDB.WithContext(t.Context()).Exec(`
		CREATE CONSTRAINT TRIGGER fail_first_user_commit
		AFTER INSERT ON users DEFERRABLE INITIALLY DEFERRED
		FOR EACH ROW EXECUTE FUNCTION fail_first_user_commit()
	`).Error; err != nil {
		t.Fatal(err)
	}

	pub := &committedPublisher{env: env}
	svc := newUserService(t, env, pub)
	created, err := svc.CreateUser(t.Context(), ports.CreateUserInput{Name: "Retry", Email: "retry@example.com"}).Get()
	if err != nil {
		t.Fatalf("CreateUser after commit retry: %v", err)
	}
	if len(pub.ids) != 1 || pub.ids[0] != created.ID || !pub.committed[0] {
		t.Fatalf("published=%v committed=%v, want one post-commit publication", pub.ids, pub.committed)
	}
	if got := countRows(t, env, "users"); got != 1 {
		t.Fatalf("users after commit retry = %d, want 1", got)
	}
	if got := countRows(t, env, "outbox_events"); got != 1 {
		t.Fatalf("outbox events after commit retry = %d, want 1", got)
	}
	var attempts int64
	if err := env.MigratorDB.WithContext(t.Context()).Raw(`SELECT last_value FROM user_commit_retry_attempt`).Scan(&attempts).Error; err != nil {
		t.Fatal(err)
	}
	if attempts != 2 {
		t.Fatalf("commit attempts = %d, want one failed and one successful transaction", attempts)
	}
}

func TestUserServiceRollsBackUserWhenOutboxInsertFails(t *testing.T) {
	env := newIsolatedDB(t, true)
	if err := env.MigratorDB.WithContext(t.Context()).Exec(`
		CREATE FUNCTION reject_test_outbox() RETURNS trigger LANGUAGE plpgsql AS $$
		BEGIN
			RAISE EXCEPTION 'test outbox rejection';
		END $$
	`).Error; err != nil {
		t.Fatal(err)
	}
	if err := env.MigratorDB.WithContext(t.Context()).Exec(`
		CREATE TRIGGER reject_test_outbox BEFORE INSERT ON outbox_events
		FOR EACH ROW EXECUTE FUNCTION reject_test_outbox()
	`).Error; err != nil {
		t.Fatal(err)
	}
	uow := store.NewUnitOfWork(env.RuntimeDB)
	repo := userpg.NewUserRepository(uow)
	outbox := userpg.NewOutboxRepository(uow)
	service := coreservices.NewUserServiceWithOutboxPublisher(repo, outbox, uow, nil, nil)
	if _, err := service.CreateUser(t.Context(), ports.CreateUserInput{Name: "Rolled Back", Email: "rollback@example.com"}).Get(); err == nil {
		t.Fatal("CreateUser succeeded despite outbox insert failure")
	}
	if got := countRows(t, env, "users"); got != 0 {
		t.Fatalf("users after outbox failure = %d, want 0", got)
	}
	if got := countRows(t, env, "outbox_events"); got != 0 {
		t.Fatalf("outbox_events after outbox failure = %d, want 0", got)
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
