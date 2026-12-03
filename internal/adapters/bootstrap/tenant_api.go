package bootstrap

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"golang-hexagonal-base/internal/adapters/http/tenanthttp"
	journalhandlers "golang-hexagonal-base/internal/modules/journal/adapters/handlers"
	readinghandlers "golang-hexagonal-base/internal/modules/reading_list/adapters/handlers"
	tenanthandlers "golang-hexagonal-base/internal/modules/tenant/adapters/handlers"
	todohandlers "golang-hexagonal-base/internal/modules/todo/adapters/handlers"
	"golang-hexagonal-base/internal/platform/database"
	"golang-hexagonal-base/internal/platform/httpresponse"
	"golang-hexagonal-base/internal/shared/configs"
	"golang-hexagonal-base/internal/shared/helpers"
	"golang-hexagonal-base/pkg/jwt"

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

func newTenantFiberApp(rt *runtime, verifier tenanthttp.TokenVerifier, logger *slog.Logger) *fiber.App {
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
	todohandlers.RegisterTenantRoutes(app, todohandlers.NewHandler(workspaces, rt.todos))
	journalhandlers.RegisterTenantRoutes(app, journalhandlers.NewHandler(workspaces, rt.journal))
	readinghandlers.RegisterTenantRoutes(app, readinghandlers.NewTenantHandler(workspaces, rt.reading))
	return app
}
