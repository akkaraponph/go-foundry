package models

import (
	"maps"
	"slices"
	"strings"
	"sync"
	"testing"

	"gorm.io/gorm/schema"
)

func parse(t *testing.T, model any) *schema.Schema {
	t.Helper()
	s, err := schema.Parse(model, &sync.Map{}, schema.NamingStrategy{})
	if err != nil {
		t.Fatalf("parse %T: %v", model, err)
	}
	return s
}

func TestModelsSchema(t *testing.T) {
	tests := []struct {
		model    any
		table    string
		pks      []string
		columns  []string
		nullable []string
		checks   []string
	}{
		{&User{}, "users",
			[]string{"id"},
			[]string{"id", "name", "email", "created_at"},
			nil,
			[]string{"chk_users_id", "chk_users_name", "chk_users_email"}},
		{&OutboxEvent{}, "outbox_events",
			[]string{"event_id"},
			[]string{"event_id", "event_type", "occurred_at", "payload"},
			nil,
			[]string{"chk_outbox_events_id", "chk_outbox_events_type", "chk_outbox_events_payload"}},
		{&Tenant{}, "tenants",
			[]string{"id"},
			[]string{"id", "name", "status", "created_at"},
			nil,
			[]string{"chk_tenants_id", "chk_tenants_name", "chk_tenants_status"}},
		{&TenantMembership{}, "tenant_memberships",
			[]string{"tenant_id", "user_id"},
			[]string{"tenant_id", "user_id", "role", "status", "created_at"},
			nil,
			[]string{
				"chk_tenant_memberships_tenant_id",
				"chk_tenant_memberships_user_id",
				"chk_tenant_memberships_role",
				"chk_tenant_memberships_status",
			}},
		{&Todo{}, "todos",
			[]string{"id"},
			[]string{"frequency", "recurrence_interval", "ends_on", "id", "tenant_id", "title", "description", "completed", "assignee_id", "due_at", "project_id", "milestone_id", "created_at"},
			[]string{"frequency", "recurrence_interval", "ends_on", "tenant_id", "assignee_id", "due_at", "project_id", "milestone_id"},
			[]string{"chk_todos_id", "chk_todos_title", "chk_todos_assignee_id"}},
		{&JournalEntry{}, "journal_entries",
			[]string{"id"},
			[]string{"id", "tenant_id", "title", "body", "created_at"},
			[]string{"tenant_id"},
			[]string{"chk_journal_entries_id", "chk_journal_entries_title", "chk_journal_entries_body"}},
		{&ReadingListItem{}, "reading_list_items",
			[]string{"id"},
			[]string{"id", "tenant_id", "title", "url", "read", "created_at"},
			[]string{"tenant_id"},
			[]string{"chk_reading_list_items_id", "chk_reading_list_items_title", "chk_reading_list_items_url"}},
	}
	for _, tt := range tests {
		t.Run(tt.table, func(t *testing.T) {
			s := parse(t, tt.model)
			if s.Table != tt.table {
				t.Fatalf("table = %q, want %q", s.Table, tt.table)
			}
			if !slices.Equal(s.DBNames, tt.columns) {
				t.Fatalf("columns = %v, want %v", s.DBNames, tt.columns)
			}
			var pks []string
			for _, pf := range s.PrimaryFields {
				if pf.AutoIncrement {
					t.Fatalf("primary key %s auto-increments", pf.DBName)
				}
				pks = append(pks, pf.DBName)
			}
			if !slices.Equal(pks, tt.pks) {
				t.Fatalf("primary keys = %v, want %v", pks, tt.pks)
			}
			for _, name := range tt.columns {
				f := s.FieldsByDBName[name]
				wantNullable := slices.Contains(tt.nullable, name)
				if wantNullable && (f.NotNull || f.PrimaryKey) {
					t.Errorf("column %s should be expansion-nullable", name)
				}
				if !wantNullable && !f.NotNull && !f.PrimaryKey {
					t.Errorf("column %s is nullable", name)
				}
			}
			timestampField := s.FieldsByDBName["created_at"]
			if timestampField == nil {
				timestampField = s.FieldsByDBName["occurred_at"]
			}
			if timestampField == nil || timestampField.AutoCreateTime != 0 || timestampField.DataType != "timestamptz" {
				t.Errorf("timestamp field = %+v, want domain-set timestamptz", timestampField)
			}
			checks := slices.Sorted(maps.Keys(s.ParseCheckConstraints()))
			if want := slices.Sorted(slices.Values(tt.checks)); !slices.Equal(checks, want) {
				t.Fatalf("checks = %v, want %v", checks, want)
			}
		})
	}
}

func TestUserEmailUniqueIgnoresCase(t *testing.T) {
	s := parse(t, &User{})
	for _, idx := range s.ParseIndexes() {
		if idx.Name != "idx_users_email_lower" {
			continue
		}
		if idx.Class != "UNIQUE" || len(idx.Fields) != 1 || idx.Fields[0].Expression != "lower(email)" {
			t.Fatalf("email index = %+v, want UNIQUE on lower(email)", idx)
		}
		return
	}
	t.Fatal("missing idx_users_email_lower")
}

func TestReadingListURLCheckRejectsUserinfo(t *testing.T) {
	chk := parse(t, &ReadingListItem{}).ParseCheckConstraints()["chk_reading_list_items_url"]
	if !strings.Contains(chk.Constraint, "[^/?#@]+([/?#]|$)") {
		t.Fatalf("url check = %q, want host anchored to reject userinfo", chk.Constraint)
	}
}

func TestTodoFilterIndexes(t *testing.T) {
	s := parse(t, &Todo{})
	want := map[string]struct {
		cols  []string
		where string
	}{
		"idx_todos_tenant_assignee_id":  {cols: []string{"tenant_id", "assignee_id", "id"}, where: "assignee_id IS NOT NULL"},
		"idx_todos_tenant_completed_id": {cols: []string{"tenant_id", "completed", "id"}, where: ""},
		"idx_todos_tenant_due_at_id":    {cols: []string{"tenant_id", "due_at", "id"}, where: "due_at IS NOT NULL"},
	}
	parsed := make(map[string]*schema.Index)
	for _, idx := range s.ParseIndexes() {
		parsed[idx.Name] = idx
	}
	for name, spec := range want {
		idx, ok := parsed[name]
		if !ok {
			t.Fatalf("missing index %s", name)
		}
		var cols []string
		for _, f := range idx.Fields {
			cols = append(cols, f.DBName)
		}
		if !slices.Equal(cols, spec.cols) {
			t.Fatalf("index %s columns = %v, want %v", name, cols, spec.cols)
		}
		if idx.Where != spec.where {
			t.Fatalf("index %s where = %q, want %q", name, idx.Where, spec.where)
		}
	}
}
