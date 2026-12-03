// Package auto manages model-based migrations for development and tests.
package auto

import "golang-hexagonal-base/internal/platform/database/models"

// All returns a new zero value of every model, in dependency order, for
// migration tooling and schema tests.
func All() []any {
	return []any{
		&models.User{},
		&models.Tenant{},
		&models.TenantMembership{},
		&models.Todo{},
		&models.JournalEntry{},
		&models.ReadingListItem{},
	}
}
