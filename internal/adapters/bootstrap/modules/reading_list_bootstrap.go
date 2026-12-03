package modules

import (
	"github.com/gofiber/fiber/v3"
	readinghandlers "golang-hexagonal-base/internal/modules/reading_list/adapters/handlers"
	readingrepo "golang-hexagonal-base/internal/modules/reading_list/adapters/repositories"
	readingservices "golang-hexagonal-base/internal/modules/reading_list/services"
	"golang-hexagonal-base/internal/platform/database/store"
)

// RegisterReadingList mounts the reading list item endpoints on the router,
// backed by an in-memory repository on the given store.
func RegisterReadingList(router fiber.Router, shared *store.Store) {
	service := readingservices.NewService(readingrepo.NewReadingListRepository(shared))
	readinghandlers.RegisterRoutes(router, readinghandlers.NewHandler(service))
}
