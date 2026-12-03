package auto

import (
	"context"
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"
)

// LockID is the PostgreSQL advisory lock key that serializes schema changes.
// AutoMigrate and the goose migrators both hold it, so runs from different
// application instances never overlap. Keep it stable across releases.
const LockID int64 = 0x736d6b5f6d6967 // "smk_mig"

// AutoMigrate applies the registered models with a 30-second time limit,
// holding LockID for the duration of its transaction.
func AutoMigrate(ctx context.Context, db *gorm.DB) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if db == nil {
		return errors.New("auto-migrate database: missing GORM connection")
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	if err := db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec("SELECT pg_advisory_xact_lock(?)", LockID).Error; err != nil {
			return fmt.Errorf("acquire migration lock: %w", err)
		}
		return tx.AutoMigrate(All()...)
	}); err != nil {
		return fmt.Errorf("auto-migrate database: %w", err)
	}
	return nil
}
