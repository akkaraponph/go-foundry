// Package modules wires each feature module's HTTP adapter to its in-memory
// repository. API bootstrap calls these functions explicitly.
package modules

import (
	"github.com/gofiber/fiber/v3"
	journalhandlers "golang-hexagonal-base/internal/modules/journal/adapters/handlers"
	journalrepo "golang-hexagonal-base/internal/modules/journal/adapters/repositories"
	journalservices "golang-hexagonal-base/internal/modules/journal/services"
	"golang-hexagonal-base/internal/platform/database/store"
)

// RegisterJournal mounts the journal entry endpoints on the router, backed by
// an in-memory repository on the given store.
func RegisterJournal(router fiber.Router, shared *store.Store) {
	service := journalservices.NewService(journalrepo.NewJournalRepository(shared))
	journalhandlers.RegisterRoutes(router, journalhandlers.NewHandler(service))
}
