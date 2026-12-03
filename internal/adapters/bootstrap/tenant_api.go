package bootstrap

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/gofiber/fiber/v3"
	"github.com/gofiber/fiber/v3/middleware/helmet"
	"github.com/gofiber/fiber/v3/middleware/limiter"
	"github.com/gofiber/fiber/v3/middleware/recover"
	"golang-hexagonal-base/internal/adapters/http/tenanthttp"
	tenanthandlers "golang-hexagonal-base/internal/modules/tenant/adapters/handlers"
	tenantpg "golang-hexagonal-base/internal/modules/tenant/adapters/repository"
	tenantports "golang-hexagonal-base/internal/modules/tenant/ports"
	tenantservices "golang-hexagonal-base/internal/modules/tenant/services"
	"golang-hexagonal-base/internal/platform/database"
	"golang-hexagonal-base/internal/platform/database/store"
	"golang-hexagonal-base/internal/platform/httpresponse"
	"golang-hexagonal-base/internal/shared/configs"
	"golang-hexagonal-base/internal/shared/helpers"
	"golang-hexagonal-base/pkg/jwt"
	"gorm.io/gorm"
)

// BuildAPI constructs the HTTP application for the configured runtime mode.
// Legacy mode remains the default; tenant mode requires PostgreSQL readiness
// and valid JWT settings, and omits legacy unscoped routes.
func BuildAPI(ctx context.Context, cfg configs.Config, logger *slog.Logger) (*fiber.App, error) {
	switch cfg.RuntimeMode {
	case "", configs.RuntimeModeLegacy:
		return NewAPI(logger), nil
	case configs.RuntimeModeTenant:
		return NewTenantAPI(ctx, cfg, logger)
	default:
		return nil, fmt.Errorf("unsupported runtime_mode %q", cfg.RuntimeMode)
	}
}

// NewTenantAPI constructs the tenant-mode Fiber app backed by PostgreSQL and
// bearer JWT authentication. It fails fast on invalid settings, unreachable
// PostgreSQL, missing migrations/policies, or an unsafe database role, and
// closes the database pool on shutdown.
func NewTenantAPI(ctx context.Context, cfg configs.Config, logger *slog.Logger) (*fiber.App, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if logger == nil {
		logger = slog.Default()
	}
	ttl := cfg.JWT.TTL
	if ttl <= 0 {
		ttl = 15 * time.Minute
	}
	jwtMgr, err := jwt.New([]byte(cfg.JWT.Secret), cfg.JWT.Issuer, cfg.JWT.Audience, ttl)
	if err != nil {
		return nil, fmt.Errorf("tenant JWT setup: %w", err)
	}

	db, err := database.Open(ctx, database.PoolConfig{
		DSN:             cfg.Database.DSN,
		MaxOpenConns:    cfg.Database.MaxOpenConns,
		MaxIdleConns:    cfg.Database.MaxIdleConns,
		ConnMaxLifetime: cfg.Database.ConnMaxLifetime,
		ConnMaxIdleTime: cfg.Database.ConnMaxIdleTime,
	})
	if err != nil {
		return nil, fmt.Errorf("tenant database setup: %w", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		return nil, fmt.Errorf("tenant database pool: %w", err)
	}
	if err := database.VerifyTenantSchemaReady(ctx, db); err != nil {
		_ = sqlDB.Close()
		return nil, fmt.Errorf("tenant database readiness: %w", err)
	}

	controlTx := store.NewUnitOfWork(db)
	tenantRepo := tenantpg.NewRepository(controlTx)
	tenantSvc := tenantservices.NewService(tenantRepo, controlTx, tenantservices.WithLogger(logger))

	app := newTenantFiberApp(db, jwtMgr, tenantSvc, logger)
	app.Hooks().OnPostShutdown(func(error) error { return sqlDB.Close() })
	return app, nil
}

func newTenantFiberApp(
	db *gorm.DB,
	verifier tenanthttp.TokenVerifier,
	workspaces tenantports.WorkspaceService,
	logger *slog.Logger,
) *fiber.App {
	app := fiber.New(fiber.Config{
		BodyLimit:    1 << 20,
		ReadTimeout:  10 * time.Second,
		WriteTimeout: 10 * time.Second,
		IdleTimeout:  30 * time.Second,
		ErrorHandler: func(c fiber.Ctx, err error) error {
			status, message, expected := httpresponse.ErrorStatus(err)
			if !expected {
				logger.ErrorContext(c.Context(), "request failed",
					"correlation_id", helpers.CorrelationID(c.Context()),
					"error", err,
				)
			}
			return httpresponse.Error(c, status, message)
		},
	})
	app.Use(recover.New())
	app.Use(helmet.New(helmet.Config{
		ContentSecurityPolicy: "default-src 'none'; frame-ancestors 'none'",
		XFrameOptions:         "DENY",
		ReferrerPolicy:        "no-referrer",
	}))
	app.Use(tenanthttp.CorrelationMiddleware())

	healthHandler := func(c fiber.Ctx) error {
		if db != nil {
			if err := database.Ping(c.Context(), db); err != nil {
				return httpresponse.Error(c, fiber.StatusServiceUnavailable, "database unavailable")
			}
		}
		return httpresponse.OK(c, fiber.Map{"status": "ok"}, "ok")
	}
	app.Get("/healthz", healthHandler)
	app.Get("/readyz", healthHandler)

	app.Use(limiter.New(limiter.Config{
		Max:        requestsPerMinute,
		Expiration: time.Minute,
		LimitReached: func(fiber.Ctx) error {
			return fiber.NewError(fiber.StatusTooManyRequests, "too many requests")
		},
	}))

	auth := tenanthttp.BearerAuthMiddleware(verifier, workspaces, logger)
	app.Use("/workspaces", auth)
	tenanthandlers.RegisterRoutes(app, tenanthandlers.NewHandler(workspaces))
	registerTenantResourceRoutes(app, db, workspaces)
	return app
}

func registerTenantResourceRoutes(_ *fiber.App, _ *gorm.DB, _ tenantports.Authorizer) {
	// Resource routes are registered in T5 (Reading List) and T6 (Todo).
}
