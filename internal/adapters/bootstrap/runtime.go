package bootstrap

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"

	eventsadapter "go-foundry/internal/adapters/events"
	userpg "go-foundry/internal/modules/core/adapters/postgres"
	userevents "go-foundry/internal/modules/core/domain/events"
	coreports "go-foundry/internal/modules/core/ports"
	coreservices "go-foundry/internal/modules/core/services"
	journalpg "go-foundry/internal/modules/journal/adapters/postgres"
	journalports "go-foundry/internal/modules/journal/ports"
	journalservices "go-foundry/internal/modules/journal/services"
	readingpg "go-foundry/internal/modules/reading_list/adapters/postgres"
	readingports "go-foundry/internal/modules/reading_list/ports"
	readingservices "go-foundry/internal/modules/reading_list/services"
	tenantpg "go-foundry/internal/modules/tenant/adapters/repository"
	tenantports "go-foundry/internal/modules/tenant/ports"
	tenantservices "go-foundry/internal/modules/tenant/services"
	todoports "go-foundry/internal/modules/todo/ports"
	todoservices "go-foundry/internal/modules/todo/services"
	"go-foundry/internal/platform/database"
	"go-foundry/internal/platform/database/store"
	"go-foundry/internal/platform/eventbus"
	"go-foundry/internal/shared/configs"
	"go-foundry/internal/shared/helpers"

	"gorm.io/gorm"
)

// runtime owns the resources built from one configuration: the PostgreSQL
// pool, the event bus, and every application service that shares them. One
// pool and one store.UnitOfWork serve all services, so repositories and
// services always agree on the transaction handle.
type runtime struct {
	db         *gorm.DB
	sqlDB      *sql.DB
	bus        *eventbus.Bus
	workspaces tenantports.WorkspaceService
	inbox      tenantports.InboxService
	users      coreports.UserService
	todos      todoports.TenantTodoService
	activity   todoports.ActivityService
	views      todoports.ViewService
	labels     todoports.TenantLabelService
	projects   todoports.TenantProjectService
	journal    journalports.TenantEntryService
	reading    readingports.TenantItemService
}

// newRuntime validates connectivity and schema readiness before returning, so a
// misconfigured or unmigrated database fails startup instead of the first
// request. It never migrates the schema: run migrations as a separate
// deployment step with a schema-owning role. The caller must Close it.
func newRuntime(ctx context.Context, dbCfg configs.Database, logger *slog.Logger) (*runtime, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if logger == nil {
		logger = slog.Default()
	}
	db, err := database.Open(ctx, database.PoolConfig{
		DSN:             dbCfg.DSN,
		MaxOpenConns:    dbCfg.MaxOpenConns,
		MaxIdleConns:    dbCfg.MaxIdleConns,
		ConnMaxLifetime: dbCfg.ConnMaxLifetime,
		ConnMaxIdleTime: dbCfg.ConnMaxIdleTime,
	})
	if err != nil {
		return nil, fmt.Errorf("database setup: %w", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		return nil, fmt.Errorf("database pool: %w", err)
	}
	if err := database.VerifyTenantSchemaReady(ctx, db); err != nil {
		_ = sqlDB.Close()
		return nil, fmt.Errorf("database readiness: %w", err)
	}

	bus := eventbus.New(logger)
	if _, err := bus.Subscribe(userevents.UserCreatedType, eventsadapter.LogUserCreated(logger)); err != nil {
		_ = bus.Close()
		_ = sqlDB.Close()
		return nil, fmt.Errorf("event subscription: %w", err)
	}

	uow := store.NewUnitOfWork(db)
	todoRepo, err := newTodoRepository(uow)
	if err != nil {
		_ = bus.Close()
		_ = sqlDB.Close()
		return nil, fmt.Errorf("todo repository setup: %w", err)
	}
	tenantRepo := tenantpg.NewWorkspaceRepository(uow)
	workspaces := tenantservices.NewWorkspaceApplicationServiceWithCleanup(
		tenantRepo, uow, todoRepo, logger,
	)
	workspaceAuth := coreports.WorkspaceAuthorizer(workspaces)
	todos := todoservices.NewTodoService(workspaceAuth, uow, todoRepo)
	return &runtime{
		db:         db,
		sqlDB:      sqlDB,
		bus:        bus,
		workspaces: workspaces,
		inbox:      tenantservices.NewInbox(tenantRepo, uow, helpers.WithClock, logger),
		users: coreservices.NewUserServiceWithOutboxPublisher(
			userpg.NewUserRepository(uow), userpg.NewOutboxRepository(uow), uow, eventsadapter.Publisher{Bus: bus}, logger,
		),
		todos:    todos,
		activity: todos,
		views:    todos,
		labels:   todoservices.NewLabelService(workspaceAuth, uow, todoRepo),
		projects: todoservices.NewProjectService(workspaceAuth, uow, todoRepo),
		journal:  journalservices.NewJournalService(workspaceAuth, uow, journalpg.NewJournalEntryRepository(uow)),
		reading:  readingservices.NewReadingListService(workspaceAuth, uow, readingpg.NewReadingListRepository(uow)),
	}, nil
}

// Close stops event delivery and then closes the connection pool.
func (r *runtime) Close() error {
	if r == nil {
		return nil
	}
	return errors.Join(r.bus.Close(), r.sqlDB.Close())
}
