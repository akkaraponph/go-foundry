package bootstrap

import (
	"context"
	"log/slog"

	coreports "go-foundry/internal/modules/core/ports"
	journalports "go-foundry/internal/modules/journal/ports"
	readingports "go-foundry/internal/modules/reading_list/ports"
	tenantports "go-foundry/internal/modules/tenant/ports"
	todoports "go-foundry/internal/modules/todo/ports"
	"go-foundry/internal/shared/configs"
	"go-foundry/internal/shared/serviceopt"
)

// serviceLogger passes the application logger to a service's functional options.
func serviceLogger(logger *slog.Logger) serviceopt.Option { return serviceopt.WithLogger(logger) }

// App exposes the PostgreSQL-backed application services for in-process
// callers. Resource services are workspace scoped: every call names the acting
// user and the workspace, and the service authorizes the actor before it
// touches data. Users are global.
//
// Close it when finished; it owns the connection pool.
type App struct {
	rt *runtime

	Workspaces  tenantports.WorkspaceService
	Users       coreports.UserService
	Todo        todoports.TenantTodoService
	Journal     journalports.TenantEntryService
	ReadingList readingports.TenantItemService
}

// NewApp opens the configured PostgreSQL database, verifies that the schema is
// migrated and row-level security is enforced for the runtime role, and wires
// the services. It returns a startup error instead of falling back to another
// store. Only cfg.Database is used.
func NewApp(ctx context.Context, cfg configs.Config, logger *slog.Logger) (*App, error) {
	rt, err := newRuntime(ctx, cfg.Database, logger)
	if err != nil {
		return nil, err
	}
	return &App{
		rt:          rt,
		Workspaces:  rt.workspaces,
		Users:       rt.users,
		Todo:        rt.todos,
		Journal:     rt.journal,
		ReadingList: rt.reading,
	}, nil
}

// Close stops event delivery and closes the connection pool. Call it once.
func (a *App) Close() error { return a.rt.Close() }
