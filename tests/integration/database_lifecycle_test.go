//go:build integration

package integration_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"go-foundry/internal/adapters/bootstrap"
	coreports "go-foundry/internal/modules/core/ports"
	tenantports "go-foundry/internal/modules/tenant/ports"
	todopg "go-foundry/internal/modules/todo/adapters/repositories"
	todoports "go-foundry/internal/modules/todo/ports"
	todoservices "go-foundry/internal/modules/todo/services"
	"go-foundry/internal/platform/database"
	"go-foundry/internal/platform/database/store"
	"go-foundry/internal/shared/configs"

	"github.com/jackc/pgx/v5/pgconn"
)

func TestReadinessRecoversAfterPostgreSQLBackendTermination(t *testing.T) {
	env := newIsolatedDB(t, true)
	cfg := newTenantConfig(env.RuntimeDSN)
	apiDSN, err := url.Parse(cfg.Database.DSN)
	if err != nil {
		t.Fatalf("parse API DSN: %v", err)
	}
	query := apiDSN.Query()
	query.Set("application_name", "readiness-recovery-test")
	apiDSN.RawQuery = query.Encode()
	cfg.Database.DSN = apiDSN.String()
	cfg.Database.MaxOpenConns = 1
	cfg.Database.MaxIdleConns = 1
	var logs bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&logs, nil))
	app, err := bootstrap.NewTenantAPI(t.Context(), cfg, logger)
	if err != nil {
		t.Fatalf("start tenant API: %v", err)
	}
	t.Cleanup(func() { _ = app.Shutdown() })

	request := func(path string) (int, string) {
		t.Helper()
		res, err := app.Test(httptest.NewRequest(http.MethodGet, path, nil))
		if err != nil {
			t.Fatalf("GET %s: %v", path, err)
		}
		defer res.Body.Close()
		body, err := io.ReadAll(res.Body)
		if err != nil {
			t.Fatalf("read GET %s response: %v", path, err)
		}
		return res.StatusCode, string(body)
	}
	if status, body := request("/readyz"); status != http.StatusOK {
		t.Fatalf("initial readiness = %d %s, want 200", status, body)
	}

	parsed := apiDSN
	runtimeRole := `"` + strings.ReplaceAll(parsed.User.Username(), `"`, `""`) + `"`
	setRuntimeConnectionLimit := func(ctx context.Context, limit int) error {
		return env.AdminDB.WithContext(ctx).Exec(fmt.Sprintf(`ALTER ROLE %s CONNECTION LIMIT %d`, runtimeRole, limit)).Error
	}
	t.Cleanup(func() {
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = setRuntimeConnectionLimit(cleanupCtx, -1)
	})
	if err := setRuntimeConnectionLimit(t.Context(), 0); err != nil {
		t.Fatalf("block new runtime connections: %v", err)
	}
	var backendPID int
	if err := env.AdminDB.WithContext(t.Context()).Raw(
		`SELECT pid FROM pg_stat_activity WHERE datname = ? AND usename = ? AND application_name = ? AND state = 'idle' LIMIT 1`,
		env.DBName, parsed.User.Username(), "readiness-recovery-test",
	).Scan(&backendPID).Error; err != nil {
		t.Fatalf("find idle API backend: %v", err)
	}
	if backendPID == 0 {
		t.Fatal("API pool has no idle backend to terminate")
	}
	var terminated bool
	if err := env.AdminDB.WithContext(t.Context()).Raw(`SELECT pg_terminate_backend(?)`, backendPID).Scan(&terminated).Error; err != nil {
		t.Fatalf("terminate API backend: %v", err)
	}
	if !terminated {
		t.Fatal("PostgreSQL did not terminate the API backend")
	}
	if status, body := request("/readyz"); status != http.StatusServiceUnavailable || !strings.Contains(body, "database unavailable") {
		t.Fatalf("readiness after backend termination = %d %s, want safe 503", status, body)
	}
	if err := setRuntimeConnectionLimit(t.Context(), -1); err != nil {
		t.Fatalf("restore runtime connection limit: %v", err)
	}
	if status, body := request("/health"); status != http.StatusOK {
		t.Fatalf("liveness during database outage = %d %s, want 200", status, body)
	}
	if status, body := request("/readyz"); status != http.StatusOK {
		t.Fatalf("readiness after pool recovery = %d %s, want 200", status, body)
	}
	logOutput := logs.String()
	for _, field := range []string{`"error_category":"unavailable"`, `"open_connections":`, `"in_use_connections":`, `"idle_connections":`, `"wait_count":`, `"wait_duration":`} {
		if !strings.Contains(logOutput, field) {
			t.Errorf("readiness log missing %s: %s", field, logOutput)
		}
	}
	password, _ := parsed.User.Password()
	if strings.Contains(logOutput, env.RuntimeDSN) || strings.Contains(logOutput, password) {
		t.Fatal("readiness log exposed database credentials")
	}
}

func TestTenantBootstrapFailureClosesDatabasePool(t *testing.T) {
	env := newIsolatedDB(t, false)
	dsn, err := url.Parse(env.RuntimeDSN)
	if err != nil {
		t.Fatalf("parse runtime DSN: %v", err)
	}
	query := dsn.Query()
	query.Set("application_name", "bootstrap-failure-pool-close-test")
	dsn.RawQuery = query.Encode()
	if _, err := bootstrap.NewTenantAPI(t.Context(), newTenantConfig(dsn.String()), nil); err == nil {
		t.Fatal("tenant API started without the migrated schema")
	}
	assertNoNamedDatabaseConnections(t, env, dsn.User.Username(), "bootstrap-failure-pool-close-test")
}

func TestNewAppCloseReleasesItsDatabasePool(t *testing.T) {
	env := newIsolatedDB(t, true)
	dsn, err := url.Parse(env.RuntimeDSN)
	if err != nil {
		t.Fatalf("parse runtime DSN: %v", err)
	}
	query := dsn.Query()
	query.Set("application_name", "new-app-close-pool-test")
	dsn.RawQuery = query.Encode()
	app, err := bootstrap.NewApp(t.Context(), configs.Config{Database: configs.Database{DSN: dsn.String()}}, nil)
	if err != nil {
		t.Fatalf("NewApp: %v", err)
	}
	if err := app.Close(); err != nil {
		t.Fatalf("App.Close: %v", err)
	}
	assertNoNamedDatabaseConnections(t, env, dsn.User.Username(), "new-app-close-pool-test")
}

func assertNoNamedDatabaseConnections(t *testing.T, env testDBEnv, role, applicationName string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	deadline := time.Now().Add(time.Second)
	for {
		var count int64
		if err := env.AdminDB.WithContext(ctx).Raw(
			`SELECT count(*) FROM pg_stat_activity WHERE datname = ? AND usename = ? AND application_name = ?`,
			env.DBName, role, applicationName,
		).Scan(&count).Error; err != nil {
			t.Fatalf("count %q sessions: %v", applicationName, err)
		}
		if count == 0 {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("found %d open PostgreSQL sessions for %q after shutdown", count, applicationName)
		}
		select {
		case <-ctx.Done():
			t.Fatalf("waiting for %q sessions to close: %v", applicationName, ctx.Err())
		case <-time.After(10 * time.Millisecond):
		}
	}
}

func TestPostgreSQLPoolReconnectsAfterBackendTermination(t *testing.T) {
	env := newIsolatedDB(t, true)
	ctx := t.Context()
	db, err := database.Open(ctx, database.PoolConfig{
		DSN:          env.RuntimeDSN,
		MaxOpenConns: 1,
		MaxIdleConns: 1,
	})
	if err != nil {
		t.Fatalf("open recovery pool: %v", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatalf("get recovery pool: %v", err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })

	conn, err := sqlDB.Conn(ctx)
	if err != nil {
		t.Fatalf("acquire pooled connection: %v", err)
	}
	var backendPID int
	if err := conn.QueryRowContext(ctx, `SELECT pg_backend_pid()`).Scan(&backendPID); err != nil {
		_ = conn.Close()
		t.Fatalf("read pooled backend PID: %v", err)
	}
	if err := conn.Close(); err != nil {
		t.Fatalf("return connection to pool: %v", err)
	}

	var terminated bool
	if err := env.AdminDB.WithContext(ctx).Raw(`SELECT pg_terminate_backend(?)`, backendPID).Scan(&terminated).Error; err != nil {
		t.Fatalf("terminate pooled backend: %v", err)
	}
	if !terminated {
		t.Fatal("PostgreSQL did not terminate the pooled backend")
	}

	var value int
	firstErr := db.WithContext(ctx).Raw(`SELECT 42`).Scan(&value).Error
	if firstErr == nil {
		if value != 42 {
			t.Fatalf("first query after reconnect = %d, want 42", value)
		}
	} else {
		var pgErr *pgconn.PgError
		if !errors.As(firstErr, &pgErr) || pgErr.Code != "57P01" {
			t.Fatalf("first query after backend termination = %v, want SQLSTATE 57P01", firstErr)
		}
		if err := sqlDB.PingContext(ctx); err != nil {
			t.Fatalf("ping pool after discarded backend: %v", err)
		}
		if err := db.WithContext(ctx).Raw(`SELECT 42`).Scan(&value).Error; err != nil {
			t.Fatalf("query after pool reconnect: %v", err)
		}
	}
	if value != 42 {
		t.Fatalf("query after reconnect = %d, want 42", value)
	}
	stats := sqlDB.Stats()
	if stats.MaxOpenConnections != 1 || stats.InUse != 0 {
		t.Fatalf("pool after reconnect = %+v, want bounded and idle", stats)
	}
	if err := sqlDB.PingContext(ctx); err != nil {
		t.Fatalf("ping recovered pool: %v", err)
	}
}

func TestPostgreSQLPoolExhaustionTimesOutThenRecovers(t *testing.T) {
	env := newIsolatedDB(t, false)
	db, err := database.Open(t.Context(), database.PoolConfig{
		DSN:          env.RuntimeDSN,
		MaxOpenConns: 1,
		MaxIdleConns: 1,
	})
	if err != nil {
		t.Fatalf("open one-connection pool: %v", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatalf("get pool: %v", err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })

	conn, err := sqlDB.Conn(t.Context())
	if err != nil {
		t.Fatalf("hold pool connection: %v", err)
	}
	defer conn.Close()

	blockedCtx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	err = sqlDB.PingContext(blockedCtx)
	cancel()
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("PingContext while pool exhausted = %v, want deadline", err)
	}
	if err := conn.Close(); err != nil {
		t.Fatalf("release held pool connection: %v", err)
	}

	recoveryCtx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	if err := sqlDB.PingContext(recoveryCtx); err != nil {
		t.Fatalf("PingContext after release: %v", err)
	}
	var value int
	if err := db.WithContext(recoveryCtx).Raw(`SELECT 42`).Scan(&value).Error; err != nil || value != 42 {
		t.Fatalf("query after pool recovery = %d, %v; want 42", value, err)
	}
	stats := sqlDB.Stats()
	if stats.MaxOpenConnections != 1 || stats.InUse != 0 {
		t.Fatalf("pool after recovery = %+v, want bounded and idle", stats)
	}
}

func TestRetryWithRetriesRealPostgreSQLDeadlock(t *testing.T) {
	env := newIsolatedDB(t, false)
	newScratchTable(t, env, `CREATE TABLE retry_deadlock_rows (id int PRIMARY KEY, value int NOT NULL DEFAULT 0)`)
	if err := env.MigratorDB.WithContext(t.Context()).Exec(`INSERT INTO retry_deadlock_rows (id) VALUES (1), (2)`).Error; err != nil {
		t.Fatal(err)
	}
	uow := store.NewUnitOfWork(env.RuntimeDB)
	var firstAttempts atomic.Int32
	var secondAttempts atomic.Int32
	var arrivals atomic.Int32
	release := make(chan struct{})
	var releaseOnce sync.Once
	start := make(chan struct{})
	errs := make(chan error, 2)
	for worker := 1; worker <= 2; worker++ {
		worker := worker
		go func() {
			<-start
			var attempts *atomic.Int32
			if worker == 1 {
				attempts = &firstAttempts
			} else {
				attempts = &secondAttempts
			}
			err := store.RetryWith(t.Context(), store.RetryPolicy{MaxAttempts: 3, BaseDelay: time.Millisecond, MaxDelay: 2 * time.Millisecond}, func(ctx context.Context) error {
				attempt := attempts.Add(1)
				return uow.UnitOfWork(ctx, func(txCtx context.Context) error {
					tx, _, err := store.Work(txCtx, uow.DB())
					if err != nil {
						return err
					}
					first, second := 1, 2
					if worker == 2 {
						first, second = 2, 1
					}
					if attempt > 1 {
						first, second = 1, 2
					}
					for i, id := range []int{first, second} {
						var locked int
						if err := tx.Raw(`SELECT id FROM retry_deadlock_rows WHERE id = ? FOR UPDATE`, id).Scan(&locked).Error; err != nil {
							return store.WrapGORMError(err)
						}
						if locked != id {
							return fmt.Errorf("locked row = %d, want %d", locked, id)
						}
						if i == 0 {
							if err := tx.Exec(`UPDATE retry_deadlock_rows SET value = value + 1 WHERE id = ?`, id).Error; err != nil {
								return store.WrapGORMError(err)
							}
							if attempt == 1 {
								if arrivals.Add(1) == 2 {
									releaseOnce.Do(func() { close(release) })
								}
								<-release
							}
						}
					}
					return nil
				})
			})
			errs <- err
		}()
	}
	close(start)
	for range 2 {
		if err := <-errs; err != nil {
			t.Fatalf("deadlock retry: %v", err)
		}
	}
	if firstAttempts.Load() < 1 || secondAttempts.Load() < 1 || firstAttempts.Load()+secondAttempts.Load() < 3 {
		t.Fatalf("attempts = (%d, %d), want at least one retry", firstAttempts.Load(), secondAttempts.Load())
	}
	var count int64
	if err := env.MigratorDB.WithContext(t.Context()).Raw(`SELECT count(*) FROM retry_deadlock_rows`).Scan(&count).Error; err != nil || count != 2 {
		t.Fatalf("rows after deadlock recovery = %d, %v; want 2", count, err)
	}
	var committedIncrements int64
	if err := env.MigratorDB.WithContext(t.Context()).Raw(`SELECT sum(value) FROM retry_deadlock_rows`).Scan(&committedIncrements).Error; err != nil || committedIncrements != 2 {
		t.Fatalf("increments after deadlock recovery = %d, %v; want exactly 2 committed attempts", committedIncrements, err)
	}
}

func TestRetryWithRetriesRealPostgreSQLSerializationFailure(t *testing.T) {
	env := newIsolatedDB(t, false)
	newScratchTable(t, env, `CREATE TABLE retry_serializable_rows (id int PRIMARY KEY, active boolean NOT NULL)`)
	if err := env.MigratorDB.WithContext(t.Context()).Exec(`INSERT INTO retry_serializable_rows VALUES (1, true), (2, true)`).Error; err != nil {
		t.Fatal(err)
	}
	uow := store.NewUnitOfWork(env.RuntimeDB)
	var attempts atomic.Int32
	var arrivals atomic.Int32
	release := make(chan struct{})
	var releaseOnce sync.Once
	start := make(chan struct{})
	errs := make(chan error, 2)
	for id := 1; id <= 2; id++ {
		id := id
		go func() {
			<-start
			var workerAttempts atomic.Int32
			err := store.RetryWith(t.Context(), store.RetryPolicy{MaxAttempts: 3, BaseDelay: time.Millisecond, MaxDelay: 2 * time.Millisecond}, func(ctx context.Context) error {
				attempts.Add(1)
				attempt := workerAttempts.Add(1)
				return uow.UnitOfWork(ctx, func(txCtx context.Context) error {
					tx, _, err := store.Work(txCtx, uow.DB())
					if err != nil {
						return err
					}
					if err := tx.Exec(`SET TRANSACTION ISOLATION LEVEL SERIALIZABLE`).Error; err != nil {
						return err
					}
					var active int
					if err := tx.Raw(`SELECT count(*) FROM retry_serializable_rows WHERE active`).Scan(&active).Error; err != nil {
						return store.WrapGORMError(err)
					}
					if attempt == 1 {
						if arrivals.Add(1) == 2 {
							releaseOnce.Do(func() { close(release) })
						}
						<-release
					}
					if active > 1 {
						if err := tx.Exec(`UPDATE retry_serializable_rows SET active = false WHERE id = ?`, id).Error; err != nil {
							return store.WrapGORMError(err)
						}
					}
					return nil
				})
			})
			errs <- err
		}()
	}
	close(start)
	for range 2 {
		if err := <-errs; err != nil {
			t.Fatalf("serialization retry: %v", err)
		}
	}
	if attempts.Load() < 3 {
		t.Fatalf("transaction attempts = %d, want serialization retry", attempts.Load())
	}
	var active int64
	if err := env.MigratorDB.WithContext(t.Context()).Raw(`SELECT count(*) FROM retry_serializable_rows WHERE active`).Scan(&active).Error; err != nil || active != 1 {
		t.Fatalf("active rows after serialization recovery = %d, %v; want 1", active, err)
	}
}

type blockingWorkspaceAuthorizer struct {
	delegate coreports.WorkspaceAuthorizer
	reached  chan struct{}
	release  chan struct{}
	once     sync.Once
}

func (a *blockingWorkspaceAuthorizer) Require(ctx context.Context, actor coreports.UserID, tenantID coreports.TenantID, permission coreports.Permission) (coreports.Access, error) {
	access, err := a.delegate.Require(ctx, actor, tenantID, permission)
	if err != nil {
		return coreports.Access{}, err
	}
	a.once.Do(func() {
		close(a.reached)
		<-a.release
	})
	return access, nil
}

func TestAuthorizedResourceRequestMayFinishAfterRevocation(t *testing.T) {
	fx := newTenantResourceFixture(t)
	ctx := t.Context()
	if _, err := fx.auth.AddMember(ctx, "u-owner", fx.wsA, tenantports.AddMemberInput{TargetUserID: "u-removed", Role: "member"}).Get(); err != nil {
		t.Fatal(err)
	}
	authorizer := &blockingWorkspaceAuthorizer{delegate: fx.auth, reached: make(chan struct{}), release: make(chan struct{})}
	service := todoservices.NewTodoService(authorizer, fx.scoped, todopg.NewTodoRepository(fx.scoped))
	created := make(chan error, 1)
	go func() {
		_, err := service.Create(ctx, "u-removed", fx.wsA, todoports.TodoInput{Title: "authorized before removal"}).Get()
		created <- err
	}()
	select {
	case <-authorizer.reached:
	case <-time.After(5 * time.Second):
		close(authorizer.release)
		t.Fatal("resource request did not reach authorization barrier")
	}
	if _, err := fx.auth.RemoveMember(ctx, "u-owner", fx.wsA, "u-removed").Get(); err != nil {
		close(authorizer.release)
		t.Fatalf("revoke member: %v", err)
	}
	close(authorizer.release)
	if err := <-created; err != nil {
		t.Fatalf("already-authorized create after revocation: %v", err)
	}
	if _, err := service.Create(ctx, "u-removed", fx.wsA, todoports.TodoInput{Title: "after removal"}).Get(); err == nil {
		t.Fatal("request authorized after revocation succeeded")
	}
}
