// Package migrations brings the PostgreSQL schema up to date in two steps:
//
//  1. auto: GORM AutoMigrate creates missing tables and adds missing columns,
//     indexes, and check constraints from the models.
//  2. migrators: goose runs the manual SQL migrations that AutoMigrate cannot
//     express, in version order.
//
// AutoMigrate never drops or renames anything, so destructive and data
// changes always go through a reviewed goose migration. Both steps hold the
// same advisory lock (auto.LockID), so concurrent runs wait for each other.
//
// Run is meant for an explicit deployment or development step. Running
// AutoMigrate on every production start lets any model edit change the live
// schema without review.
package migrations

import (
	"context"
	"errors"
	"fmt"
	"time"

	"golang-hexagonal-base/internal/platform/database/migrations/auto"
	"golang-hexagonal-base/internal/platform/database/migrations/migrators"

	"github.com/pressly/goose/v3"
	"gorm.io/gorm"
)

// ExpansionVersion is the Goose version that completes additive schema
// expansion before target workspaces, owners, and backfill mappings are loaded.
const ExpansionVersion int64 = 2

// BackfillMapping assigns one pre-existing resource row to an active workspace.
type BackfillMapping struct {
	ResourceTable string
	RecordID      string
	TenantID      string
}

// Expand runs AutoMigrate and applies Goose migrations up to ExpansionVersion.
// Use it on populated databases before provisioning target workspaces and
// calling StageBackfillMappings and Finalize.
func Expand(ctx context.Context, db *gorm.DB) ([]*goose.MigrationResult, error) {
	if err := auto.AutoMigrate(ctx, db); err != nil {
		return nil, fmt.Errorf("expand migrations: %w", err)
	}
	results, err := migrators.UpTo(ctx, db, ExpansionVersion)
	if err != nil {
		return results, fmt.Errorf("expand migrations: %w", err)
	}
	return results, nil
}

// StageBackfillMappings replaces the staged rows in tenant_backfill_mappings
// within a single locked transaction. An empty slice is valid for a fresh
// database with no pre-existing resource rows.
func StageBackfillMappings(ctx context.Context, db *gorm.DB, mappings []BackfillMapping) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if db == nil {
		return errors.New("stage backfill mappings: missing GORM connection")
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	if err := db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec("SELECT pg_advisory_xact_lock(?)", auto.LockID).Error; err != nil {
			return fmt.Errorf("acquire migration lock: %w", err)
		}
		if err := tx.Exec("DELETE FROM tenant_backfill_mappings").Error; err != nil {
			return fmt.Errorf("clear staged backfill mappings: %w", err)
		}
		for _, m := range mappings {
			if err := tx.Exec(
				"INSERT INTO tenant_backfill_mappings (resource_table, record_id, tenant_id) VALUES (?, ?, ?)",
				m.ResourceTable, m.RecordID, m.TenantID,
			).Error; err != nil {
				return fmt.Errorf("insert backfill mapping: %w", err)
			}
		}
		return nil
	}); err != nil {
		return fmt.Errorf("stage backfill mappings: %w", err)
	}
	return nil
}

// Finalize applies the remaining Goose migrations after Expand and backfill
// mapping staging.
func Finalize(ctx context.Context, db *gorm.DB) ([]*goose.MigrationResult, error) {
	results, err := migrators.Up(ctx, db)
	if err != nil {
		return results, fmt.Errorf("finalize migrations: %w", err)
	}
	return results, nil
}

// Run applies AutoMigrate and then every pending goose migration. It returns
// the goose migrations it applied. If AutoMigrate fails, goose does not run.
func Run(ctx context.Context, db *gorm.DB) ([]*goose.MigrationResult, error) {
	if err := auto.AutoMigrate(ctx, db); err != nil {
		return nil, fmt.Errorf("run migrations: %w", err)
	}
	results, err := migrators.Up(ctx, db)
	if err != nil {
		return results, fmt.Errorf("run migrations: %w", err)
	}
	return results, nil
}
