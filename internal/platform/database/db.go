package database

import (
	"context"

	"golang-hexagonal-base/internal/platform/database/migrations/auto"
	"gorm.io/gorm"
)

// AutoMigrate applies the registered models in a single PostgreSQL transaction.
// Call it explicitly for development or tests with a configured GORM connection.
func AutoMigrate(ctx context.Context, db *gorm.DB) error {
	return auto.AutoMigrate(ctx, db)
}
