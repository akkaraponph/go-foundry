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
	"fmt"

	"golang-hexagonal-base/internal/platform/database/migrations/auto"
	"golang-hexagonal-base/internal/platform/database/migrations/migrators"

	"github.com/pressly/goose/v3"
	"gorm.io/gorm"
)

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
