package bootstrap

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"

	eventsadapter "golang-hexagonal-base/internal/adapters/events"
	userpg "golang-hexagonal-base/internal/modules/core/adapters/postgres"
	userevents "golang-hexagonal-base/internal/modules/core/domain/events"
	coreports "golang-hexagonal-base/internal/modules/core/ports"
	coreservices "golang-hexagonal-base/internal/modules/core/services"
	journalpg "golang-hexagonal-base/internal/modules/journal/adapters/postgres"
	journalports "golang-hexagonal-base/internal/modules/journal/ports"
	journalservices "golang-hexagonal-base/internal/modules/journal/services"
	readingpg "golang-hexagonal-base/internal/modules/reading_list/adapters/postgres"
	readingports "golang-hexagonal-base/internal/modules/reading_list/ports"
	readingservices "golang-hexagonal-base/internal/modules/reading_list/services"
	tenantpg "golang-hexagonal-base/internal/modules/tenant/adapters/repository"
	tenantports "golang-hexagonal-base/internal/modules/tenant/ports"
	tenantservices "golang-hexagonal-base/internal/modules/tenant/services"
	todopg "golang-hexagonal-base/internal/modules/todo/adapters/postgres"
	todoports "golang-hexagonal-base/internal/modules/todo/ports"
	todoservices "golang-hexagonal-base/internal/modules/todo/services"
	"golang-hexagonal-base/internal/platform/database"
	"golang-hexagonal-base/internal/platform/database/store"
	"golang-hexagonal-base/internal/platform/eventbus"
	"golang-hexagonal-base/internal/shared/configs"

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
	users      coreports.UserService
	todos      todoports.TenantTodoService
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
	workspaces := tenantservices.NewTenantService(tenantpg.NewRepository(uow), uow, tenantservices.WithLogger(logger))
	return &runtime{
		db:         db,
		sqlDB:      sqlDB,
		bus:        bus,
		workspaces: workspaces,
		users: coreservices.NewUserServiceWithPublisher(
			userpg.NewUserRepository(uow), uow, eventsadapter.Publisher{Bus: bus}, serviceLogger(logger),
		),
		todos:   todoservices.NewTenantService(workspaces, uow, todopg.NewRepository(uow), serviceLogger(logger)),
		journal: journalservices.NewTenantService(workspaces, uow, journalpg.NewRepository(uow), serviceLogger(logger)),
		reading: readingservices.NewTenantService(workspaces, uow, readingpg.NewRepository(uow), serviceLogger(logger)),
	}, nil
}

// Close stops event delivery and then closes the connection pool.
func (r *runtime) Close() error {
	if r == nil {
		return nil
	}
	return errors.Join(r.bus.Close(), r.sqlDB.Close())
}
