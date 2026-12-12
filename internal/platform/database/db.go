package database

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"go-foundry/internal/platform/database/migrations/auto"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// PoolConfig bounds the PostgreSQL connection pool owned by bootstrap.
type PoolConfig struct {
	DSN             string
	MaxOpenConns    int
	MaxIdleConns    int
	ConnMaxLifetime time.Duration
	ConnMaxIdleTime time.Duration
}

// Open initializes a PostgreSQL connection pool and verifies connectivity
// within a bounded deadline. Call Close on the underlying *sql.DB at shutdown.
func Open(ctx context.Context, cfg PoolConfig) (*gorm.DB, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if strings.TrimSpace(cfg.DSN) == "" {
		return nil, errors.New("open database: missing DSN")
	}
	maxOpen := cfg.MaxOpenConns
	if maxOpen <= 0 {
		maxOpen = 25
	}
	maxIdle := cfg.MaxIdleConns
	if maxIdle <= 0 {
		maxIdle = 10
	}
	if maxIdle > maxOpen {
		maxIdle = maxOpen
	}
	maxLifetime := cfg.ConnMaxLifetime
	if maxLifetime <= 0 {
		maxLifetime = 5 * time.Minute
	}
	maxIdleTime := cfg.ConnMaxIdleTime
	if maxIdleTime <= 0 {
		maxIdleTime = time.Minute
	}

	db, err := gorm.Open(postgres.Open(cfg.DSN), &gorm.Config{
		Logger:               logger.Default.LogMode(logger.Silent),
		TranslateError:       false,
		DisableAutomaticPing: true,
	})
	if err != nil {
		return nil, fmt.Errorf("open database: %w", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		return nil, fmt.Errorf("open database pool: %w", err)
	}
	sqlDB.SetMaxOpenConns(maxOpen)
	sqlDB.SetMaxIdleConns(maxIdle)
	sqlDB.SetConnMaxLifetime(maxLifetime)
	sqlDB.SetConnMaxIdleTime(maxIdleTime)

	pingCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := sqlDB.PingContext(pingCtx); err != nil {
		_ = sqlDB.Close()
		return nil, fmt.Errorf("ping database: %w", err)
	}
	return db, nil
}

// Ping checks database readiness within a bounded timeout.
func Ping(ctx context.Context, db *gorm.DB) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if db == nil {
		return errors.New("ping database: missing GORM connection")
	}
	sqlDB, err := db.DB()
	if err != nil {
		return fmt.Errorf("ping database: %w", err)
	}
	pingCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	return sqlDB.PingContext(pingCtx)
}

// VerifyTenantSchemaReady checks that the finalized multi-tenant tables,
// non-null constraints, active-owner index, and RLS policies are present, and
// that the connected runtime role does not bypass RLS on resource tables.
func VerifyTenantSchemaReady(ctx context.Context, db *gorm.DB) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if db == nil {
		return errors.New("verify tenant schema: missing GORM connection")
	}
	checkCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	var tableCount int64
	if err := db.WithContext(checkCtx).Raw(`
		SELECT count(*)
		FROM information_schema.tables
		WHERE table_schema = current_schema()
		  AND table_type = 'BASE TABLE'
		  AND table_name IN (
			'users', 'outbox_events', 'invitations', 'notifications', 'tenants', 'tenant_memberships',
			'reading_list_items', 'todos', 'journal_entries', 'labels', 'todo_labels', 'projects', 'milestones', 'todo_activities', 'todo_views'
		  )
	`).Scan(&tableCount).Error; err != nil {
		return fmt.Errorf("verify tenant tables: %w", err)
	}
	if tableCount != 15 {
		return fmt.Errorf("verify tenant schema: expected 15 required tables, found %d", tableCount)
	}

	var ownerIdxCount int64
	if err := db.WithContext(checkCtx).Raw(`
		SELECT count(*)
		FROM pg_indexes
		WHERE schemaname = current_schema()
		  AND tablename = 'tenant_memberships'
		  AND indexname = 'idx_tenant_memberships_active_owner'
	`).Scan(&ownerIdxCount).Error; err != nil {
		return fmt.Errorf("verify active-owner index: %w", err)
	}
	if ownerIdxCount != 1 {
		return errors.New("verify tenant schema: missing idx_tenant_memberships_active_owner")
	}

	var collaborationReady bool
	if err := db.WithContext(checkCtx).Raw(`
        SELECT count(*) = 3 AND EXISTS (
            SELECT FROM pg_constraint WHERE conrelid='todos'::regclass
                AND conname='recurrence_valid' AND convalidated
        )
        FROM pg_index
        WHERE indisunique AND indisvalid AND (indrelid, indexrelid) IN (
            ('invitations'::regclass, to_regclass('invitation_pending')),
            ('notifications'::regclass, to_regclass('notification_once')),
            ('todo_activities'::regclass, to_regclass('occurrence_once'))
        )
    `).Scan(&collaborationReady).Error; err != nil {
		return fmt.Errorf("verify collaboration schema: %w", err)
	}
	if !collaborationReady {
		return errors.New("missing collaboration constraints")
	}
	var nonNullCount int64
	if err := db.WithContext(checkCtx).Raw(`
		SELECT count(*)
		FROM information_schema.columns
		WHERE table_schema = current_schema()
		  AND table_name IN ('reading_list_items', 'todos', 'journal_entries', 'labels', 'todo_labels', 'projects', 'milestones', 'todo_activities', 'todo_views')
		  AND column_name = 'tenant_id'
		  AND is_nullable = 'NO'
	`).Scan(&nonNullCount).Error; err != nil {
		return fmt.Errorf("verify finalized tenant_id columns: %w", err)
	}
	if nonNullCount != 9 {
		return fmt.Errorf("verify tenant schema: expected 9 finalized non-null tenant_id columns, found %d", nonNullCount)
	}

	type rlsCheck struct {
		RoleSuper      bool  `gorm:"column:rolsuper"`
		RoleBypassRLS  bool  `gorm:"column:rolbypassrls"`
		EnforcedTables int64 `gorm:"column:enforced_tables"`
	}
	var rls rlsCheck
	if err := db.WithContext(checkCtx).Raw(`
		SELECT
			r.rolsuper,
			r.rolbypassrls,
			(
				SELECT count(*)
				FROM pg_class c
				JOIN pg_namespace n ON n.oid = c.relnamespace
				WHERE n.nspname = current_schema()
				  AND c.relname IN ('reading_list_items', 'todos', 'journal_entries', 'labels', 'todo_labels', 'projects', 'milestones', 'todo_activities', 'todo_views')
				  AND c.relrowsecurity = true
				  AND (c.relowner <> r.oid OR c.relforcerowsecurity = true)
				  AND EXISTS (
					SELECT 1 FROM pg_policy p
						WHERE p.polrelid = c.oid AND p.polname = c.relname || '_tenant_isolation'
				  )
			) AS enforced_tables
		FROM pg_roles r
		WHERE r.rolname = current_user
	`).Scan(&rls).Error; err != nil {
		return fmt.Errorf("verify tenant RLS readiness: %w", err)
	}
	if rls.RoleSuper || rls.RoleBypassRLS {
		return errors.New("verify tenant schema: runtime database role must not be superuser or have BYPASSRLS")
	}
	if rls.EnforcedTables != 9 {
		return fmt.Errorf("verify tenant schema: expected 9 RLS-enforced resource tables for current role, found %d", rls.EnforcedTables)
	}
	return nil
}

// AutoMigrate applies the registered models in a single PostgreSQL transaction.
// Call it explicitly for development or tests with a configured GORM connection.
func AutoMigrate(ctx context.Context, db *gorm.DB) error {
	return auto.AutoMigrate(ctx, db)
}
