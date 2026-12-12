# Database migrations

The schema is updated in two steps. `migrations.Run(ctx, db)` runs both, in
this order:

| Step | Package | What it does |
| --- | --- | --- |
| 1. auto | `auto/` | GORM `AutoMigrate` creates missing tables, columns, indexes, and check constraints from `internal/platform/database/models`. It never drops or renames anything. |
| 2. goose | `migrators/` | Runs manual SQL migrations from `migrators/sql/` in version order. |

Both steps take the same PostgreSQL advisory lock (`auto.LockID`), so two
instances starting at once wait for each other.

## Adding a table, column, or index

Change the model in `models/` and register any new model in `auto.All()`.
AutoMigrate creates it on the next run. Do not write a goose migration for it;
`TestNoMigrationCreatesModelTable` fails if a goose file creates a model table.

## Changes AutoMigrate cannot make

Write a goose migration for data backfills, renames, drops, type changes,
tightened constraints on existing data, and `CREATE INDEX CONCURRENTLY`.
Create the next file with the goose CLI:

```sh
goose -dir internal/platform/database/migrations/migrators/sql -s create trim_todo_titles sql
```

Fill in both `-- +goose Up` and `-- +goose Down`. Never edit, rename, or
renumber a released file. `00001_baseline.sql` is intentionally empty: it marks
where goose history starts.

## Running

Run `migrations.Run` as an explicit deployment or development step, not on
every production start. To run only the manual step, or to roll back, use
`migrators.Up`, `UpTo`, `Down`, `DownTo`, and `Status`, or the goose CLI against
the same database. Rollbacks only undo goose migrations; they never undo
AutoMigrate.

## Workspace labels, projects, and milestones

Apply migrations before deploying the updated API or service bundle. AutoMigrate
adds the four organization tables and the optional todo assignment columns.
Goose `00005` adds label uniqueness, association integrity, and label RLS.
Goose `00006` adds project and milestone relationship checks, delete behavior,
and RLS. Existing todos start with both assignment columns set to null.

Label uniqueness uses PostgreSQL Unicode case folding in a UTF-8 database on
PostgreSQL 18 or newer. `00005` replaces the existing Todo tenant/ID index with
a unique index for the association foreign key. Rolling the Goose migrations
back leaves the AutoMigrate tables and columns in place. Startup requires the
organization RLS policies to be present.

## Collaboration and recurrence

Apply both migration steps before starting the new runtime. AutoMigrate adds
nullable recurrence columns and the four collaboration tables. Existing todos
have no rule and no history is synthesized. Goose `00007_collaboration.sql`
adds role, deadline and recurrence checks, foreign keys, uniqueness for pending
invitations, recipient events and successor creation, and tenant policies for
`todo_views` and `todo_activities`. The global inbox and invitation tables use
recipient and control-plane authorization. Rollback removes these constraints
and policies but leaves tables and columns. Keep the updated runtime stopped
until the forward migration is restored.
