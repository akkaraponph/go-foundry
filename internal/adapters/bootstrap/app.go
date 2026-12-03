package bootstrap

import (
	journalrepo "golang-hexagonal-base/internal/adapters/repositories/modules/journal"
	readingrepo "golang-hexagonal-base/internal/adapters/repositories/modules/readinglist"
	todorepo "golang-hexagonal-base/internal/adapters/repositories/modules/todo"
	"golang-hexagonal-base/internal/adapters/repositories/store"
	"golang-hexagonal-base/internal/core/ports"
	"golang-hexagonal-base/internal/core/services"
	journalports "golang-hexagonal-base/internal/modules/journal/ports"
	journalservices "golang-hexagonal-base/internal/modules/journal/services"
	readingports "golang-hexagonal-base/internal/modules/readinglist/ports"
	readingservices "golang-hexagonal-base/internal/modules/readinglist/services"
)

var _ ports.Transactor = (*store.Store)(nil)

// App exposes the application services for delivery adapters.
type App struct {
	Todo        ports.TodoService
	Journal     journalports.EntryService
	ReadingList readingports.ItemService
	// Transactor runs Todo, Journal, and Reading List changes in one
	// transaction. Pass the callback's context to each service call.
	Transactor ports.Transactor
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
		Transactor:  shared,
	}
}
