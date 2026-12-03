package migrators

import (
	"context"
	"errors"
	"io/fs"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"

	"golang-hexagonal-base/internal/platform/database/migrations/auto"
	"gorm.io/gorm"
	"gorm.io/gorm/schema"
)

var fileName = regexp.MustCompile(`^(\d{5})_[a-z0-9_]+\.sql$`)

type migrationFile struct {
	name     string
	up, down string
}

func readMigrations(t *testing.T) []migrationFile {
	t.Helper()
	entries, err := fs.ReadDir(FS(), ".")
	if err != nil {
		t.Fatalf("read migrations: %v", err)
	}
	var files []migrationFile
	for _, entry := range entries {
		data, err := fs.ReadFile(FS(), entry.Name())
		if err != nil {
			t.Fatalf("read %s: %v", entry.Name(), err)
		}
		text := string(data)
		upAt := strings.Index(text, "-- +goose Up\n")
		downAt := strings.Index(text, "-- +goose Down\n")
		if upAt < 0 || downAt < upAt {
			t.Fatalf("%s needs a -- +goose Up section followed by a -- +goose Down section", entry.Name())
		}
		files = append(files, migrationFile{name: entry.Name(), up: text[upAt:downAt], down: text[downAt:]})
	}
	return files
}

func TestMigrationFilesAreSequentialAndReversible(t *testing.T) {
	files := readMigrations(t)
	if len(files) == 0 {
		t.Fatal("no migrations embedded")
	}
	for i, file := range files {
		match := fileName.FindStringSubmatch(file.name)
		if match == nil {
			t.Fatalf("%s: want NNNNN_lower_snake_case.sql", file.name)
		}
		if version, _ := strconv.Atoi(match[1]); version != i+1 {
			t.Fatalf("%s: version %d, want %d (no gaps or duplicates)", file.name, version, i+1)
		}
	}
}

func TestRequiresConnection(t *testing.T) {
	if _, err := NewProvider(nil); !errors.Is(err, ErrMissingDB) {
		t.Errorf("NewProvider(nil) error = %v, want ErrMissingDB", err)
	}
	ops := map[string]func(context.Context, *gorm.DB) error{
		"Up":     func(ctx context.Context, db *gorm.DB) error { _, err := Up(ctx, db); return err },
		"UpTo":   func(ctx context.Context, db *gorm.DB) error { _, err := UpTo(ctx, db, 1); return err },
		"Down":   func(ctx context.Context, db *gorm.DB) error { _, err := Down(ctx, db); return err },
		"DownTo": func(ctx context.Context, db *gorm.DB) error { _, err := DownTo(ctx, db, 0); return err },
		"Status": func(ctx context.Context, db *gorm.DB) error { _, err := Status(ctx, db); return err },
	}
	for name, op := range ops {
		if err := op(t.Context(), nil); !errors.Is(err, ErrMissingDB) {
			t.Errorf("%s(nil) error = %v, want ErrMissingDB", name, err)
		}
	}
}

func TestCanceledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	// A canceled run must return before using the connection.
	if _, err := Up(ctx, &gorm.DB{}); !errors.Is(err, context.Canceled) {
		t.Fatalf("Up error = %v, want context.Canceled", err)
	}
}

// TestNoMigrationCreatesModelTable keeps table creation with AutoMigrate.
// A goose migration that creates a model's table fails on any database where
// AutoMigrate has already run.
func TestNoMigrationCreatesModelTable(t *testing.T) {
	for _, model := range auto.All() {
		s, err := schema.Parse(model, &sync.Map{}, schema.NamingStrategy{})
		if err != nil {
			t.Fatalf("parse %T: %v", model, err)
		}
		create := regexp.MustCompile(`(?i)\bCREATE\s+TABLE\s+(IF\s+NOT\s+EXISTS\s+)?("?public"?\.)?"?` + regexp.QuoteMeta(s.Table) + `"?\b`)
		for _, file := range readMigrations(t) {
			if create.MatchString(file.up) {
				t.Errorf("%s creates table %s, which AutoMigrate owns", file.name, s.Table)
			}
		}
	}
}
