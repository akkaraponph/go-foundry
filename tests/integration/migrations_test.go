//go:build integration

package integration_test

import (
	"strings"
	"testing"
	"time"

	"golang-hexagonal-base/internal/platform/database"
	"golang-hexagonal-base/internal/platform/database/migrations"
	"golang-hexagonal-base/internal/platform/database/migrations/migrators"
)

func TestV1_FreshInstallRepeatApplyAndConstraintPreservation(t *testing.T) {
	env := newIsolatedDB(t, true)
	ctx := t.Context()

	// Runtime role passes tenant schema & RLS readiness.
	if err := database.VerifyTenantSchemaReady(ctx, env.RuntimeDB); err != nil {
		t.Fatalf("VerifyTenantSchemaReady(runtime) = %v, want nil", err)
	}
	// Table-owner migration role must be rejected for runtime because it owns the tables and would bypass RLS.
	if err := database.VerifyTenantSchemaReady(ctx, env.MigratorDB); err == nil {
		t.Fatal("VerifyTenantSchemaReady(migrator owner) succeeded, want rejection because table owner bypasses non-forced RLS")
	}

	// Repeat apply: both migrations.Run and standalone database.AutoMigrate must
	// succeed with 0 new Goose steps and must NOT relax finalized NOT NULL constraints.
	applied, err := migrations.Run(ctx, env.MigratorDB)
	if err != nil {
		t.Fatalf("repeat migrations.Run: %v", err)
	}
	if len(applied) != 0 {
		t.Fatalf("repeat migrations.Run applied %d migrations, want 0", len(applied))
	}
	if err := database.AutoMigrate(ctx, env.MigratorDB); err != nil {
		t.Fatalf("repeat database.AutoMigrate: %v", err)
	}
	if err := database.VerifyTenantSchemaReady(ctx, env.RuntimeDB); err != nil {
		t.Fatalf("VerifyTenantSchemaReady after repeat AutoMigrate = %v, want nil (finalized NOT NULL must not be relaxed)", err)
	}
}

func TestV1_PopulatedUpgradeMappingValidationAndRecovery(t *testing.T) {
	env := newIsolatedDB(t, false)
	ctx := t.Context()

	// Simulate pre-multi-tenancy legacy schema + Goose baseline (v1).
	legacyDDL := `
		CREATE TABLE users (
			id text PRIMARY KEY CONSTRAINT chk_users_id CHECK (btrim(id) <> ''),
			name text NOT NULL CONSTRAINT chk_users_name CHECK (btrim(name) <> '' AND char_length(name) <= 100),
			email text NOT NULL CONSTRAINT chk_users_email CHECK (btrim(email) <> '' AND char_length(email) <= 254),
			created_at timestamptz NOT NULL
		);
		CREATE UNIQUE INDEX idx_users_email_lower ON users (lower(email));

		CREATE TABLE reading_list_items (
			id text PRIMARY KEY CONSTRAINT chk_reading_list_items_id CHECK (btrim(id) <> ''),
			title text NOT NULL CONSTRAINT chk_reading_list_items_title CHECK (btrim(title) <> ''),
			url text NOT NULL CONSTRAINT chk_reading_list_items_url CHECK (url ~* '^https?://[^/?#@]+([/?#]|$)'),
			read boolean NOT NULL DEFAULT false,
			created_at timestamptz NOT NULL
		);

		CREATE TABLE todos (
			id text PRIMARY KEY CONSTRAINT chk_todos_id CHECK (btrim(id) <> ''),
			title text NOT NULL CONSTRAINT chk_todos_title CHECK (btrim(title) <> ''),
			description text NOT NULL DEFAULT '',
			completed boolean NOT NULL DEFAULT false,
			created_at timestamptz NOT NULL
		);

		CREATE TABLE journal_entries (
			id text PRIMARY KEY CONSTRAINT chk_journal_entries_id CHECK (btrim(id) <> ''),
			title text NOT NULL CONSTRAINT chk_journal_entries_title CHECK (btrim(title) <> ''),
			body text NOT NULL CONSTRAINT chk_journal_entries_body CHECK (btrim(body) <> ''),
			created_at timestamptz NOT NULL
		);
	`
	if err := env.MigratorDB.WithContext(ctx).Exec(legacyDDL).Error; err != nil {
		t.Fatalf("create legacy schema: %v", err)
	}
	if _, err := migrators.UpTo(ctx, env.MigratorDB, 1); err != nil {
		t.Fatalf("apply baseline v1: %v", err)
	}

	ts := time.Date(2026, 11, 15, 9, 30, 0, 0, time.UTC)
	for _, stmt := range []string{
		`INSERT INTO users (id, name, email, created_at) VALUES ('u-owner-1', 'Owner One', 'owner1@example.com', '2026-11-15T09:30:00Z')`,
		`INSERT INTO users (id, name, email, created_at) VALUES ('u-owner-2', 'Owner Two', 'owner2@example.com', '2026-11-15T09:30:00Z')`,
		`INSERT INTO users (id, name, email, created_at) VALUES ('u-member', 'Member Only', 'member@example.com', '2026-11-15T09:30:00Z')`,
		`INSERT INTO reading_list_items (id, title, url, read, created_at) VALUES ('rl-1', 'Go Spec', 'https://go.dev/ref/spec', true, '2026-11-15T09:30:00Z')`,
		`INSERT INTO reading_list_items (id, title, url, read, created_at) VALUES ('rl-2', 'PG Docs', 'https://www.postgresql.org/docs/', false, '2026-11-15T09:30:00Z')`,
		`INSERT INTO todos (id, title, description, completed, created_at) VALUES ('td-1', 'Migrate DB', 'Safely', false, '2026-11-15T09:30:00Z')`,
		`INSERT INTO journal_entries (id, title, body, created_at) VALUES ('jr-1', 'Day 1', 'Initial notes', '2026-11-15T09:30:00Z')`,
	} {
		if err := env.MigratorDB.WithContext(ctx).Exec(stmt).Error; err != nil {
			t.Fatalf("seed legacy data %q: %v", stmt, err)
		}
	}

	// Phase 1: Expand schema (AutoMigrate + Goose UpTo v2).
	expResults, err := migrations.Expand(ctx, env.MigratorDB)
	if err != nil {
		t.Fatalf("migrations.Expand: %v", err)
	}
	if len(expResults) != 1 || expResults[0].Source.Version != migrations.ExpansionVersion {
		t.Fatalf("Expand applied %+v, want only version %d", expResults, migrations.ExpansionVersion)
	}

	// Before finalization, runtime readiness must fail because tenant_id is still nullable and RLS is absent.
	grantRuntimePermissions(t, env.MigratorDB, env.RuntimeDSN)
	if err := database.VerifyTenantSchemaReady(ctx, env.RuntimeDB); err == nil {
		t.Fatal("VerifyTenantSchemaReady succeeded before Finalize, want failure")
	}

	// Provision active workspaces with owners, plus inactive and ownerless workspaces to test invalid targets.
	for _, stmt := range []string{
		`INSERT INTO tenants (id, name, status, created_at) VALUES ('ws-1', 'Workspace One', 'active', '2026-12-03T00:00:00Z')`,
		`INSERT INTO tenant_memberships (tenant_id, user_id, role, status, created_at) VALUES ('ws-1', 'u-owner-1', 'owner', 'active', '2026-12-03T00:00:00Z')`,
		`INSERT INTO tenants (id, name, status, created_at) VALUES ('ws-2', 'Workspace Two', 'active', '2026-12-03T00:00:00Z')`,
		`INSERT INTO tenant_memberships (tenant_id, user_id, role, status, created_at) VALUES ('ws-2', 'u-owner-2', 'owner', 'active', '2026-12-03T00:00:00Z')`,
		`INSERT INTO tenants (id, name, status, created_at) VALUES ('ws-inactive', 'Archived', 'inactive', '2026-12-03T00:00:00Z')`,
		`INSERT INTO tenant_memberships (tenant_id, user_id, role, status, created_at) VALUES ('ws-inactive', 'u-owner-1', 'owner', 'active', '2026-12-03T00:00:00Z')`,
		`INSERT INTO tenants (id, name, status, created_at) VALUES ('ws-ownerless', 'No Owner', 'active', '2026-12-03T00:00:00Z')`,
		`INSERT INTO tenant_memberships (tenant_id, user_id, role, status, created_at) VALUES ('ws-ownerless', 'u-member', 'member', 'active', '2026-12-03T00:00:00Z')`,
	} {
		if err := env.MigratorDB.WithContext(ctx).Exec(stmt).Error; err != nil {
			t.Fatalf("provision workspaces %q: %v", stmt, err)
		}
	}

	badMappings := []struct {
		name     string
		mappings []migrations.BackfillMapping
		wantSub  string
	}{
		{
			name: "missing mapping for existing row",
			mappings: []migrations.BackfillMapping{
				{ResourceTable: "reading_list_items", RecordID: "rl-1", TenantID: "ws-1"},
				{ResourceTable: "reading_list_items", RecordID: "rl-2", TenantID: "ws-2"},
				{ResourceTable: "todos", RecordID: "td-1", TenantID: "ws-1"},
			},
			wantSub: "missing tenant_id mapping on journal_entries",
		},
		{
			name: "conflicting duplicate mapping",
			mappings: []migrations.BackfillMapping{
				{ResourceTable: "reading_list_items", RecordID: "rl-1", TenantID: "ws-1"},
				{ResourceTable: "reading_list_items", RecordID: "rl-1", TenantID: "ws-2"},
				{ResourceTable: "reading_list_items", RecordID: "rl-2", TenantID: "ws-2"},
				{ResourceTable: "todos", RecordID: "td-1", TenantID: "ws-1"},
				{ResourceTable: "journal_entries", RecordID: "jr-1", TenantID: "ws-2"},
			},
			wantSub: "conflicting or duplicate backfill mapping",
		},
		{
			name: "invalid resource table",
			mappings: []migrations.BackfillMapping{
				{ResourceTable: "users", RecordID: "u-owner-1", TenantID: "ws-1"},
			},
			wantSub: "invalid backfill resource_table",
		},
		{
			name: "nonexistent record id",
			mappings: []migrations.BackfillMapping{
				{ResourceTable: "todos", RecordID: "td-missing", TenantID: "ws-1"},
			},
			wantSub: "missing todos.td-missing",
		},
		{
			name: "inactive target tenant",
			mappings: []migrations.BackfillMapping{
				{ResourceTable: "reading_list_items", RecordID: "rl-1", TenantID: "ws-inactive"},
				{ResourceTable: "reading_list_items", RecordID: "rl-2", TenantID: "ws-2"},
				{ResourceTable: "todos", RecordID: "td-1", TenantID: "ws-1"},
				{ResourceTable: "journal_entries", RecordID: "jr-1", TenantID: "ws-2"},
			},
			wantSub: "ws-inactive",
		},
		{
			name: "ownerless target tenant",
			mappings: []migrations.BackfillMapping{
				{ResourceTable: "reading_list_items", RecordID: "rl-1", TenantID: "ws-ownerless"},
				{ResourceTable: "reading_list_items", RecordID: "rl-2", TenantID: "ws-2"},
				{ResourceTable: "todos", RecordID: "td-1", TenantID: "ws-1"},
				{ResourceTable: "journal_entries", RecordID: "jr-1", TenantID: "ws-2"},
			},
			wantSub: "ws-ownerless",
		},
	}

	for _, tc := range badMappings {
		t.Run(tc.name, func(t *testing.T) {
			if err := migrations.StageBackfillMappings(ctx, env.MigratorDB, tc.mappings); err != nil {
				t.Fatalf("StageBackfillMappings: %v", err)
			}
			if _, err := migrations.Finalize(ctx, env.MigratorDB); err == nil || !strings.Contains(err.Error(), tc.wantSub) {
				t.Fatalf("Finalize error = %v, want substring %q", err, tc.wantSub)
			}
		})
	}

	// Correct mappings and run Finalize: must succeed and preserve all IDs, values, and timestamps.
	validMappings := []migrations.BackfillMapping{
		{ResourceTable: "reading_list_items", RecordID: "rl-1", TenantID: "ws-1"},
		{ResourceTable: "reading_list_items", RecordID: "rl-2", TenantID: "ws-2"},
		{ResourceTable: "todos", RecordID: "td-1", TenantID: "ws-1"},
		{ResourceTable: "journal_entries", RecordID: "jr-1", TenantID: "ws-2"},
	}
	if err := migrations.StageBackfillMappings(ctx, env.MigratorDB, validMappings); err != nil {
		t.Fatalf("StageBackfillMappings(valid): %v", err)
	}
	if _, err := migrations.Finalize(ctx, env.MigratorDB); err != nil {
		t.Fatalf("Finalize(valid): %v", err)
	}
	grantRuntimePermissions(t, env.MigratorDB, env.RuntimeDSN)

	if err := database.VerifyTenantSchemaReady(ctx, env.RuntimeDB); err != nil {
		t.Fatalf("VerifyTenantSchemaReady after populated upgrade: %v", err)
	}

	type migratedItem struct {
		ID        string    `gorm:"column:id"`
		TenantID  string    `gorm:"column:tenant_id"`
		Title     string    `gorm:"column:title"`
		URL       string    `gorm:"column:url"`
		Read      bool      `gorm:"column:read"`
		CreatedAt time.Time `gorm:"column:created_at"`
	}
	var item migratedItem
	if err := env.MigratorDB.WithContext(ctx).Raw(
		`SELECT id, tenant_id, title, url, read, created_at FROM reading_list_items WHERE id = 'rl-1'`,
	).Scan(&item).Error; err != nil {
		t.Fatalf("query migrated rl-1: %v", err)
	}
	if item.ID != "rl-1" || item.TenantID != "ws-1" || item.Title != "Go Spec" ||
		item.URL != "https://go.dev/ref/spec" || !item.Read || !item.CreatedAt.Equal(ts) {
		t.Fatalf("migrated rl-1 = %+v, want preserved fields + ws-1", item)
	}

	// Clean rerun after populated finalization must not relax constraints.
	if _, err := migrations.Run(ctx, env.MigratorDB); err != nil {
		t.Fatalf("rerun migrations.Run after populated upgrade: %v", err)
	}
	if err := database.VerifyTenantSchemaReady(ctx, env.RuntimeDB); err != nil {
		t.Fatalf("VerifyTenantSchemaReady after populated rerun: %v", err)
	}
}
