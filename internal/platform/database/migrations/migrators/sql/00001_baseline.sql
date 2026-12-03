-- Baseline. GORM AutoMigrate (package auto) creates and extends the tables
-- from the models before goose runs, so this migration changes nothing. It
-- marks where goose history starts.
--
-- Add manual migrations after it for changes AutoMigrate cannot make: data
-- backfills, renames, drops, type changes, and concurrent index builds.

-- +goose Up

-- +goose Down
