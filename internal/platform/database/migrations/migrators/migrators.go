// Package migrators applies manual, versioned PostgreSQL migrations with goose.
//
// GORM AutoMigrate (package auto) creates the tables and adds new columns and
// indexes from the models first. Goose then runs the changes AutoMigrate
// cannot make: data backfills, renames, drops, type changes, and concurrent
// index builds. Do not create a model's table here.
//
// Migrations are SQL files in sql/, embedded in the binary and named
// NNNNN_description.sql. Each file holds a "-- +goose Up" section and a
// "-- +goose Down" section. Add a new file with the next version; never edit,
// rename, or renumber a file that has been released. Version 1 is an empty
// baseline that marks where goose history starts.
//
// Goose runs each migration in its own transaction and records applied
// versions in the goose_db_version table, so the goose CLI can inspect the
// same database. A PostgreSQL session advisory lock on auto.LockID makes
// concurrent runs, and AutoMigrate, wait for each other. Mark a file
// "-- +goose NO TRANSACTION" only when it must run outside a transaction,
// such as CREATE INDEX CONCURRENTLY.
package migrators

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"time"

	"golang-hexagonal-base/internal/platform/database/migrations/auto"

	"github.com/pressly/goose/v3"
	"github.com/pressly/goose/v3/lock"
	"gorm.io/gorm"
)

// DefaultTimeout bounds a run whose context has no deadline.
const DefaultTimeout = 5 * time.Minute

// ErrMissingDB reports a call without a GORM connection.
var ErrMissingDB = errors.New("missing GORM connection")

//go:embed sql/*.sql
var embedded embed.FS

// FS returns the embedded migration files, named NNNNN_description.sql.
func FS() fs.FS {
	files, err := fs.Sub(embedded, "sql")
	if err != nil {
		panic(err) // The embed pattern guarantees the directory exists.
	}
	return files
}

// NewProvider returns a goose provider for db's PostgreSQL connection pool.
// Do not call Close on the provider: it closes the pool that GORM owns.
func NewProvider(db *gorm.DB) (*goose.Provider, error) {
	if db == nil {
		return nil, ErrMissingDB
	}
	sqlDB, err := db.DB()
	if err != nil {
		return nil, fmt.Errorf("get connection pool: %w", err)
	}
	locker, err := lock.NewPostgresSessionLocker(lock.WithLockID(auto.LockID))
	if err != nil {
		return nil, fmt.Errorf("create migration lock: %w", err)
	}
	return goose.NewProvider(goose.DialectPostgres, sqlDB, FS(),
		goose.WithSessionLocker(locker),
		goose.WithDisableGlobalRegistry(true),
	)
}

// Up applies every pending migration.
func Up(ctx context.Context, db *gorm.DB) ([]*goose.MigrationResult, error) {
	return run(ctx, db, "migrate up", func(ctx context.Context, p *goose.Provider) ([]*goose.MigrationResult, error) {
		return p.Up(ctx)
	})
}

// UpTo applies the pending migrations up to and including version.
func UpTo(ctx context.Context, db *gorm.DB, version int64) ([]*goose.MigrationResult, error) {
	return run(ctx, db, fmt.Sprintf("migrate up to %d", version), func(ctx context.Context, p *goose.Provider) ([]*goose.MigrationResult, error) {
		return p.UpTo(ctx, version)
	})
}

// Down rolls back the most recent applied migration. Rollbacks drop tables
// and their data; run them only with explicit authorization.
func Down(ctx context.Context, db *gorm.DB) ([]*goose.MigrationResult, error) {
	return run(ctx, db, "migrate down", func(ctx context.Context, p *goose.Provider) ([]*goose.MigrationResult, error) {
		result, err := p.Down(ctx)
		if result == nil {
			return nil, err
		}
		return []*goose.MigrationResult{result}, err
	})
}

// DownTo rolls back every applied migration after version; version itself
// stays applied, and 0 rolls back everything. Rollbacks drop tables and their
// data; run them only with explicit authorization.
func DownTo(ctx context.Context, db *gorm.DB, version int64) ([]*goose.MigrationResult, error) {
	return run(ctx, db, fmt.Sprintf("migrate down to %d", version), func(ctx context.Context, p *goose.Provider) ([]*goose.MigrationResult, error) {
		return p.DownTo(ctx, version)
	})
}

// Status reports whether each migration has been applied.
func Status(ctx context.Context, db *gorm.DB) ([]*goose.MigrationStatus, error) {
	ctx, cancel, provider, err := prepare(ctx, db)
	if err != nil {
		return nil, fmt.Errorf("migration status: %w", err)
	}
	defer cancel()
	statuses, err := provider.Status(ctx)
	if err != nil {
		return nil, fmt.Errorf("migration status: %w", err)
	}
	return statuses, nil
}

func run(
	ctx context.Context,
	db *gorm.DB,
	operation string,
	apply func(context.Context, *goose.Provider) ([]*goose.MigrationResult, error),
) ([]*goose.MigrationResult, error) {
	ctx, cancel, provider, err := prepare(ctx, db)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", operation, err)
	}
	defer cancel()
	results, err := apply(ctx, provider)
	if err != nil {
		return results, fmt.Errorf("%s: %w", operation, err)
	}
	return results, nil
}

func prepare(ctx context.Context, db *gorm.DB) (context.Context, context.CancelFunc, *goose.Provider, error) {
	if err := ctx.Err(); err != nil {
		return nil, nil, nil, err
	}
	provider, err := NewProvider(db)
	if err != nil {
		return nil, nil, nil, err
	}
	if _, ok := ctx.Deadline(); ok {
		ctx, cancel := context.WithCancel(ctx)
		return ctx, cancel, provider, nil
	}
	ctx, cancel := context.WithTimeout(ctx, DefaultTimeout)
	return ctx, cancel, provider, nil
}
