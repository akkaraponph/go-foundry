package auto

import (
	"context"
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// LockID is the PostgreSQL advisory lock key that serializes schema changes.
// AutoMigrate and the goose migrators both hold it, so runs from different
// application instances never overlap. Keep it stable across releases.
const LockID int64 = 0x736d6b5f6d6967 // "smk_mig"

type finalizedColumn struct {
	TableName  string `gorm:"column:table_name"`
	ColumnName string `gorm:"column:column_name"`
}

// AutoMigrate applies the registered models with a 30-second time limit,
// holding LockID for the duration of its transaction. Columns already
// finalized as NOT NULL by Goose are preserved even when the model keeps an
// expansion-nullable field declaration.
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
		var finalized []finalizedColumn
		if err := tx.Raw(`
			SELECT table_name, column_name
			FROM information_schema.columns
			WHERE table_schema = current_schema()
			  AND table_name IN ('reading_list_items', 'todos', 'journal_entries')
			  AND column_name = 'tenant_id'
			  AND is_nullable = 'NO'
		`).Scan(&finalized).Error; err != nil {
			return fmt.Errorf("inspect finalized columns: %w", err)
		}
		if err := tx.AutoMigrate(All()...); err != nil {
			return err
		}
		for _, col := range finalized {
			if err := tx.Exec(
				"ALTER TABLE ? ALTER COLUMN ? SET NOT NULL",
				clause.Table{Name: col.TableName},
				clause.Column{Name: col.ColumnName},
			).Error; err != nil {
				return fmt.Errorf("preserve finalized not-null on %s.%s: %w", col.TableName, col.ColumnName, err)
			}
		}
		return nil
	}); err != nil {
		return fmt.Errorf("auto-migrate database: %w", err)
	}
	return nil
}
