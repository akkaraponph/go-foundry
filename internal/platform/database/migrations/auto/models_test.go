package auto

import (
	"maps"
	"slices"
	"sync"
	"testing"

	"gorm.io/gorm/schema"
)

func TestAllCoversEveryModelOnce(t *testing.T) {
	tables := map[string]bool{}
	for _, model := range All() {
		parsed, err := schema.Parse(model, &sync.Map{}, schema.NamingStrategy{})
		if err != nil {
			t.Fatalf("parse %T: %v", model, err)
		}
		table := parsed.Table
		if tables[table] {
			t.Fatalf("table %s listed twice", table)
		}
		tables[table] = true
	}
	want := []string{"invitations", "journal_entries", "labels", "milestones", "notifications", "outbox_events", "projects", "reading_list_items", "tenant_memberships", "tenants", "todo_activities", "todo_labels", "todo_views", "todos", "users"}
	if got := slices.Sorted(maps.Keys(tables)); !slices.Equal(got, want) {
		t.Fatalf("All tables = %v, want %v", got, want)
	}
}
