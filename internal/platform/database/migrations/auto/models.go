// Package auto manages model-based migrations for development and tests.
package auto

import "go-foundry/internal/platform/database/models"

// All returns a new zero value of every model, in dependency order, for
// migration tooling and schema tests.
func All() []any {
	return []any{
		&models.User{},
		&models.OutboxEvent{},
		&models.Tenant{},
		&models.TenantMembership{},
		&models.Project{},
		&models.Milestone{},
		&models.Todo{},
		&models.Label{},
		&models.TodoLabel{},
		&models.JournalEntry{},
		&models.ReadingListItem{},
		&models.Invitation{},
		&models.Notification{},
		&models.TodoActivity{},
		&models.TodoView{},
	}
}
