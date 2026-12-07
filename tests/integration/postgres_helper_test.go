//go:build integration

package integration_test

import (
	"context"
	"crypto/rand"
	"fmt"
	"net"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	tenant "go-foundry/internal/modules/tenant/domain"
	"go-foundry/internal/platform/database"
	"go-foundry/internal/platform/database/migrations"
	"go-foundry/internal/platform/database/store"
	"go-foundry/internal/shared/helpers"

	"gorm.io/gorm"
)

type testDBEnv struct {
	DBName      string
	MigratorDSN string
	RuntimeDSN  string
	AdminDB     *gorm.DB
	MigratorDB  *gorm.DB
	RuntimeDB   *gorm.DB
}

func adminDSN(t *testing.T) string {
	t.Helper()
	dsn := strings.TrimSpace(os.Getenv("TEST_DATABASE_ADMIN_DSN"))
	if dsn == "" {
		t.Skip("TEST_DATABASE_ADMIN_DSN is not set; skipping PostgreSQL integration test")
	}
	if err := validateTestAdminDSN(dsn); err != nil {
		t.Fatalf("unsafe TEST_DATABASE_ADMIN_DSN: %v", err)
	}
	return dsn
}

func validateTestAdminDSN(dsn string) error {
	parsed, err := url.Parse(dsn)
	if err != nil || (parsed.Scheme != "postgres" && parsed.Scheme != "postgresql") {
		return fmt.Errorf("must be a PostgreSQL URL for a disposable local test database")
	}
	host := strings.ToLower(parsed.Hostname())
	ip := net.ParseIP(host)
	if (host != "localhost" && (ip == nil || !ip.IsLoopback())) || !strings.HasSuffix(strings.ToLower(strings.TrimPrefix(parsed.Path, "/")), "_test") {
		return fmt.Errorf("requires a loopback PostgreSQL host and an admin database name ending in _test; tests create and drop isolated databases and roles")
	}
	return nil
}

func TestValidateTestAdminDSN(t *testing.T) {
	tests := []struct {
		name string
		dsn  string
		want bool
	}{
		{name: "local disposable database", dsn: "postgres://user:pw@127.0.0.1:5432/hexagonal_test?sslmode=disable", want: true},
		{name: "localhost alias", dsn: "postgres://user:pw@localhost:5432/hexagonal_test", want: true},
		{name: "remote host", dsn: "postgres://user:pw@db.example/hexagonal_test", want: false},
		{name: "non-test database", dsn: "postgres://user:pw@127.0.0.1:5432/hexagonal", want: false},
		{name: "non-PostgreSQL URL", dsn: "https://example.test/hexagonal_test", want: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validateTestAdminDSN(tt.dsn)
			if got := err == nil; got != tt.want {
				t.Fatalf("validateTestAdminDSN accepted=%t, want %t (err=%v)", got, tt.want, err)
			}
		})
	}
}

func replaceDSNDatabaseAndUser(t *testing.T, baseDSN, user, password, dbName string) string {
	t.Helper()
	parsed, err := url.Parse(baseDSN)
	if err != nil {
		t.Fatalf("parse TEST_DATABASE_ADMIN_DSN: %v", err)
	}
	parsed.User = url.UserPassword(user, password)
	parsed.Path = "/" + dbName
	return parsed.String()
}

// newIsolatedDB creates a fresh database with separate non-superuser migrator
// (schema/table owner) and runtime (non-owner, NOBYPASSRLS) roles.
func newIsolatedDB(t *testing.T, runMigrations bool) testDBEnv {
	t.Helper()
	ctx := t.Context()
	baseDSN := adminDSN(t)

	adminDB, err := database.Open(ctx, database.PoolConfig{DSN: baseDSN, MaxOpenConns: 4, MaxIdleConns: 2})
	if err != nil {
		t.Fatalf("open admin database: %v", err)
	}
	adminSQL, err := adminDB.DB()
	if err != nil {
		t.Fatalf("admin sql.DB: %v", err)
	}

	suffix := strings.ToLower(rand.Text()[:12])
	dbName := "test_db_" + suffix
	migratorRole := "mig_" + suffix
	runtimeRole := "app_" + suffix
	migPass := "pw_mig_" + rand.Text()
	runPass := "pw_app_" + rand.Text()

	execAdmin := func(sqlStmt string) {
		t.Helper()
		if err := adminDB.WithContext(ctx).Exec(sqlStmt).Error; err != nil {
			t.Fatalf("admin exec %q: %v", sqlStmt, err)
		}
	}

	execAdmin(fmt.Sprintf(`CREATE ROLE %s LOGIN PASSWORD '%s' NOSUPERUSER NOCREATEDB NOCREATEROLE NOBYPASSRLS`, migratorRole, migPass))
	execAdmin(fmt.Sprintf(`CREATE ROLE %s LOGIN PASSWORD '%s' NOSUPERUSER NOCREATEDB NOCREATEROLE NOBYPASSRLS`, runtimeRole, runPass))
	execAdmin(fmt.Sprintf(`CREATE DATABASE %s OWNER %s`, dbName, migratorRole))

	t.Cleanup(func() {
		cleanCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = adminDB.WithContext(cleanCtx).Exec(
			"SELECT pg_terminate_backend(pid) FROM pg_stat_activity WHERE datname = ? AND pid <> pg_backend_pid()",
			dbName,
		).Error
		_ = adminDB.WithContext(cleanCtx).Exec(fmt.Sprintf(`DROP DATABASE IF EXISTS %s`, dbName)).Error
		_ = adminDB.WithContext(cleanCtx).Exec(fmt.Sprintf(`DROP ROLE IF EXISTS %s`, runtimeRole)).Error
		_ = adminDB.WithContext(cleanCtx).Exec(fmt.Sprintf(`DROP ROLE IF EXISTS %s`, migratorRole)).Error
		_ = adminSQL.Close()
	})

	migDSN := replaceDSNDatabaseAndUser(t, baseDSN, migratorRole, migPass, dbName)
	runDSN := replaceDSNDatabaseAndUser(t, baseDSN, runtimeRole, runPass, dbName)

	migDB, err := database.Open(ctx, database.PoolConfig{DSN: migDSN, MaxOpenConns: 5, MaxIdleConns: 2})
	if err != nil {
		t.Fatalf("open migrator database: %v", err)
	}
	t.Cleanup(func() {
		if sqlDB, err := migDB.DB(); err == nil {
			_ = sqlDB.Close()
		}
	})

	// Configure least-privilege schema grants so tables created by migratorRole
	// grant DML (never DDL or ownership) to runtimeRole.
	for _, stmt := range []string{
		fmt.Sprintf(`REVOKE ALL ON SCHEMA public FROM PUBLIC`),
		fmt.Sprintf(`GRANT ALL ON SCHEMA public TO %s`, migratorRole),
		fmt.Sprintf(`GRANT USAGE ON SCHEMA public TO %s`, runtimeRole),
		fmt.Sprintf(`ALTER DEFAULT PRIVILEGES FOR ROLE %s IN SCHEMA public GRANT SELECT, INSERT, UPDATE, DELETE ON TABLES TO %s`, migratorRole, runtimeRole),
	} {
		if err := migDB.WithContext(ctx).Exec(stmt).Error; err != nil {
			t.Fatalf("grant setup %q: %v", stmt, err)
		}
	}

	if runMigrations {
		if _, err := migrations.Run(ctx, migDB); err != nil {
			t.Fatalf("migrations.Run: %v", err)
		}
		// Revoke access to operational migration tables from runtime role.
		for _, revokeStmt := range []string{
			fmt.Sprintf(`REVOKE ALL ON TABLE goose_db_version FROM %s`, runtimeRole),
			fmt.Sprintf(`REVOKE ALL ON TABLE tenant_backfill_mappings FROM %s`, runtimeRole),
			fmt.Sprintf(`REVOKE SELECT, UPDATE, DELETE ON TABLE outbox_events FROM %s, PUBLIC`, runtimeRole),
		} {
			if err := migDB.WithContext(ctx).Exec(revokeStmt).Error; err != nil {
				t.Fatalf("revoke operational table %q: %v", revokeStmt, err)
			}
		}
	}

	runDB, err := database.Open(ctx, database.PoolConfig{DSN: runDSN, MaxOpenConns: 5, MaxIdleConns: 2})
	if err != nil {
		t.Fatalf("open runtime database: %v", err)
	}
	t.Cleanup(func() {
		if sqlDB, err := runDB.DB(); err == nil {
			_ = sqlDB.Close()
		}
	})

	return testDBEnv{
		DBName:      dbName,
		MigratorDSN: migDSN,
		RuntimeDSN:  runDSN,
		AdminDB:     adminDB,
		MigratorDB:  migDB,
		RuntimeDB:   runDB,
	}
}

func grantRuntimePermissions(t *testing.T, migDB *gorm.DB, runtimeDSN string) {
	t.Helper()
	parsed, err := url.Parse(runtimeDSN)
	if err != nil {
		t.Fatalf("parse runtime DSN: %v", err)
	}
	runtimeRole := parsed.User.Username()
	ctx := t.Context()
	for _, stmt := range []string{
		fmt.Sprintf(`GRANT SELECT, INSERT, UPDATE, DELETE ON ALL TABLES IN SCHEMA public TO %s`, runtimeRole),
		fmt.Sprintf(`REVOKE ALL ON TABLE goose_db_version FROM %s`, runtimeRole),
		fmt.Sprintf(`REVOKE ALL ON TABLE tenant_backfill_mappings FROM %s`, runtimeRole),
		fmt.Sprintf(`REVOKE SELECT, UPDATE, DELETE ON TABLE outbox_events FROM %s, PUBLIC`, runtimeRole),
	} {
		if err := migDB.WithContext(ctx).Exec(stmt).Error; err != nil {
			t.Fatalf("grantRuntimePermissions %q: %v", stmt, err)
		}
	}
}

// inTenant runs fn in one transaction bound to access, the way a service does:
// it opens the unit of work, then binds the authorized tenant inside it.
func inTenant(ctx context.Context, uow *store.UnitOfWork, access tenant.Access, fn func(context.Context) error) error {
	return uow.UnitOfWork(ctx, func(txCtx context.Context) error {
		scoped, err := helpers.BindTenant(txCtx, uow, access)
		if err != nil {
			return err
		}
		return fn(scoped)
	})
}
