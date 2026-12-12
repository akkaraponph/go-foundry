package bootstrap

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	middlewares "go-foundry/internal/adapters/http/middlewares"
	httputils "go-foundry/internal/adapters/http/utils"
	journalhandlers "go-foundry/internal/modules/journal/adapters/handlers"
	readinghandlers "go-foundry/internal/modules/reading_list/adapters/handlers"
	tenanthandlers "go-foundry/internal/modules/tenant/adapters/handlers"
	todohandlers "go-foundry/internal/modules/todo/adapters/handlers"
	"go-foundry/internal/platform/database"
	"go-foundry/internal/platform/httpresponse"
	"go-foundry/internal/shared/configs"
	apperrors "go-foundry/internal/shared/errors"
	"go-foundry/internal/shared/helpers"
	"go-foundry/pkg/jwt"

	"github.com/gofiber/fiber/v3"
	"github.com/gofiber/fiber/v3/middleware/helmet"
	"github.com/gofiber/fiber/v3/middleware/limiter"
	"github.com/gofiber/fiber/v3/middleware/recover"
)

// Per-client request limit. The key is the connection's remote IP; forwarded
// headers are not trusted, so behind a reverse proxy configure Fiber's
// TrustProxy settings before relying on per-client limits.
const requestsPerMinute = 300

// BuildAPI constructs the HTTP application. The only runtime mode is tenant:
// PostgreSQL-backed, workspace scoped, authenticated with bearer JWTs. A
// legacy or unknown mode is a startup error rather than a silent fallback.
func BuildAPI(ctx context.Context, cfg configs.Config, logger *slog.Logger) (*fiber.App, error) {
	switch cfg.RuntimeMode {
	case "", configs.RuntimeModeTenant:
		return NewTenantAPI(ctx, cfg, logger)
	default:
		return nil, fmt.Errorf("unsupported runtime_mode %q", cfg.RuntimeMode)
	}
}

// NewTenantAPI constructs the Fiber app backed by PostgreSQL and bearer JWT
// authentication. It fails fast on invalid settings, unreachable PostgreSQL,
// missing migrations/policies, or an unsafe database role, and closes the
// database pool on shutdown.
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
	rt, err := newRuntime(ctx, cfg.Database, logger)
	if err != nil {
		return nil, err
	}
	app := newTenantFiberApp(rt, jwtMgr, logger)
	app.Hooks().OnPostShutdown(func(error) error { return rt.Close() })
	return app, nil
}

func newTenantFiberApp(rt *runtime, verifier middlewares.TokenVerifier, logger *slog.Logger) *fiber.App {
	db, workspaces := rt.db, rt.workspaces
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
	app.Use(httputils.CorrelationMiddleware())

	health := func(c fiber.Ctx) error {
		return httpresponse.OK(c, fiber.Map{"status": "ok"}, "ok")
	}
	app.Get("/health", health)
	app.Get("/readyz", func(c fiber.Ctx) error {
		if err := database.Ping(c.Context(), db); err != nil {
			if rt.sqlDB != nil {
				stats := rt.sqlDB.Stats()
				logger.WarnContext(c.Context(), "database readiness check failed",
					"error_category", databaseFailureCategory(c.Context(), err),
					"error_type", fmt.Sprintf("%T", err),
					"open_connections", stats.OpenConnections,
					"in_use_connections", stats.InUse,
					"idle_connections", stats.Idle,
					"wait_count", stats.WaitCount,
					"wait_duration", stats.WaitDuration,
				)
			}
			return httpresponse.Error(c, fiber.StatusServiceUnavailable, "database unavailable")
		}
		return httpresponse.OK(c, fiber.Map{"status": "ok"}, "ok")
	})

	app.Use(limiter.New(limiter.Config{
		Max:        requestsPerMinute,
		Expiration: time.Minute,
		LimitReached: func(fiber.Ctx) error {
			return fiber.NewError(fiber.StatusTooManyRequests, "too many requests")
		},
	}))

	auth := middlewares.ProvisionedJWTGuard(verifier, workspaces, logger)
	app.Use("/workspaces", auth)
	tenanthandlers.RegisterInbox(app, auth, rt.inbox)
	tenanthandlers.RegisterRoutes(app, tenanthandlers.NewWorkspaceHandler(workspaces))
	todohandlers.RegisterTenantRoutes(app, todohandlers.NewTodoHandler(workspaces, rt.todos))
	todohandlers.RegisterActivityRoutes(app, rt.activity)
	todohandlers.RegisterViewRoutes(app, rt.views)
	todohandlers.RegisterLabelRoutes(app, todohandlers.NewLabelHandler(workspaces, rt.labels))
	todohandlers.RegisterProjectRoutes(app, todohandlers.NewProjectHandler(workspaces, rt.projects))
	journalhandlers.RegisterTenantRoutes(app, journalhandlers.NewJournalHandler(workspaces, rt.journal))
	readinghandlers.RegisterTenantRoutes(app, readinghandlers.NewReadingListHandler(workspaces, rt.reading))
	return app
}

func databaseFailureCategory(ctx context.Context, err error) string {
	switch {
	case errors.Is(err, context.Canceled):
		return "canceled"
	case errors.Is(err, context.DeadlineExceeded):
		return "timeout"
	}

	classified := database.ClassifyError(ctx, err)
	switch {
	case errors.Is(classified, apperrors.ErrRepositoryUnavailable):
		return "unavailable"
	case errors.Is(classified, apperrors.ErrRepositoryRetryTransaction):
		return "transaction_retryable"
	default:
		return "database_error"
	}
}
