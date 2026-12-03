package bootstrap

import (
	todorepo "golang-hexagonal-base/internal/adapters/repositories/modules/todo"
	"golang-hexagonal-base/internal/modules/core/ports"
	"golang-hexagonal-base/internal/modules/core/services"
	journalrepo "golang-hexagonal-base/internal/modules/journal/adapters/repositories"
	journalports "golang-hexagonal-base/internal/modules/journal/ports"
	journalservices "golang-hexagonal-base/internal/modules/journal/services"
	readingrepo "golang-hexagonal-base/internal/modules/reading_list/adapters/repositories"
	readingports "golang-hexagonal-base/internal/modules/reading_list/ports"
	readingservices "golang-hexagonal-base/internal/modules/reading_list/services"
	"golang-hexagonal-base/internal/platform/database/store"
)

// App exposes the application services for delivery adapters.
type App struct {
	Todo        ports.TodoService
	Journal     journalports.EntryService
	ReadingList readingports.ItemService
	// UnitOfWork runs Todo, Journal, and Reading List changes in one
	// transaction. Pass the callback's context to each service call.
	UnitOfWork ports.UnitOfWork
}

// NewApp wires the features with in-memory repositories that share one store.
func NewApp() *App {
	shared := store.NewStore()
	todos := todorepo.NewTodoRepository(shared)
	entries := journalrepo.NewJournalRepository(shared)
	items := readingrepo.NewReadingListRepository(shared)

	return &App{
		Todo:        services.NewTodoService(todos),
		Journal:     journalservices.NewService(entries),
		ReadingList: readingservices.NewService(items),
		UnitOfWork:  shared,
	}
}
