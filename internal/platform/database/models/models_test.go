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
		model   any
		table   string
		columns []string
		checks  []string
	}{
		{&User{}, "users",
			[]string{"id", "name", "email", "created_at"},
			[]string{"chk_users_id", "chk_users_name", "chk_users_email"}},
		{&Todo{}, "todos",
			[]string{"id", "title", "description", "completed", "created_at"},
			[]string{"chk_todos_id", "chk_todos_title"}},
		{&JournalEntry{}, "journal_entries",
			[]string{"id", "title", "body", "created_at"},
			[]string{"chk_journal_entries_id", "chk_journal_entries_title", "chk_journal_entries_body"}},
		{&ReadingListItem{}, "reading_list_items",
			[]string{"id", "title", "url", "read", "created_at"},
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
			if pk := s.PrioritizedPrimaryField; pk == nil || pk.DBName != "id" || pk.AutoIncrement {
				t.Fatalf("primary key = %+v, want non-incrementing id", pk)
			}
			for _, name := range tt.columns {
				f := s.FieldsByDBName[name]
				if !f.NotNull && !f.PrimaryKey {
					t.Errorf("column %s is nullable", name)
				}
			}
			if f := s.FieldsByDBName["created_at"]; f.AutoCreateTime != 0 || f.DataType != "timestamptz" {
				t.Errorf("created_at = (autoCreate %v, type %q), want domain-set timestamptz", f.AutoCreateTime, f.DataType)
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
