package bootstrap

import (
	"log/slog"
	"time"

	"github.com/gofiber/fiber/v3"
	"github.com/gofiber/fiber/v3/middleware/helmet"
	"github.com/gofiber/fiber/v3/middleware/limiter"
	"github.com/gofiber/fiber/v3/middleware/recover"
	"golang-hexagonal-base/internal/adapters/bootstrap/modules"
	eventsadapter "golang-hexagonal-base/internal/adapters/events"
	"golang-hexagonal-base/internal/adapters/http/handlers"
	"golang-hexagonal-base/internal/adapters/http/routes"
	"golang-hexagonal-base/internal/adapters/repositories"
	userevents "golang-hexagonal-base/internal/modules/core/domain/events"
	"golang-hexagonal-base/internal/modules/core/services"
	"golang-hexagonal-base/internal/platform/database/store"
	"golang-hexagonal-base/internal/platform/eventbus"
	"golang-hexagonal-base/internal/platform/httpresponse"
)

// Per-client request limits. The key is the connection's remote IP; forwarded
// headers are not trusted, so behind a reverse proxy configure Fiber's
// TrustProxy settings before relying on these per-client limits.
const (
	requestsPerMinute      = 300
	registrationsPerMinute = 10
)

// NewAPI constructs the HTTP app and its in-memory dependencies. logger
// receives the event bus, the user-created observer, and unexpected request
// errors; nil falls back to slog.Default().
func NewAPI(logger *slog.Logger) *fiber.App {
	if logger == nil {
		logger = slog.Default()
	}
	bus := eventbus.New(logger)
	if _, err := bus.Subscribe(userevents.UserCreatedType, eventsadapter.LogUserCreated(logger)); err != nil {
		panic(err) // Invalid startup wiring is a programming error.
	}
	app := fiber.New(fiber.Config{
		BodyLimit:    1 << 20,
		ReadTimeout:  10 * time.Second,
		WriteTimeout: 10 * time.Second,
		IdleTimeout:  30 * time.Second,
		ErrorHandler: func(c fiber.Ctx, err error) error {
			status, message, expected := httpresponse.ErrorStatus(err)
			if !expected {
				logger.ErrorContext(c.Context(), "request failed", "error", err)
			}
			return httpresponse.Error(c, status, message)
		},
	})
	app.Use(recover.New())
	// A JSON API serves no active content, so the policy forbids everything.
	app.Use(helmet.New(helmet.Config{
		ContentSecurityPolicy: "default-src 'none'; frame-ancestors 'none'",
		XFrameOptions:         "DENY",
		ReferrerPolicy:        "no-referrer",
	}))
	// Registered before the limiters so health probes are never throttled.
	app.Get("/healthz", func(c fiber.Ctx) error {
		return httpresponse.OK(c, fiber.Map{"status": "ok"}, "ok")
	})
	tooManyRequests := func(fiber.Ctx) error {
		return fiber.NewError(fiber.StatusTooManyRequests, "too many requests")
	}
	app.Use(limiter.New(limiter.Config{
		Max:          requestsPerMinute,
		Expiration:   time.Minute,
		LimitReached: tooManyRequests,
	}))
	// Registration is public and grows in-memory state, so it gets a tighter
	// budget of its own.
	app.Use(limiter.New(limiter.Config{
		Next: func(c fiber.Ctx) bool {
			return c.Method() != fiber.MethodPost || c.Path() != "/users"
		},
		Max:          registrationsPerMinute,
		Expiration:   time.Minute,
		LimitReached: tooManyRequests,
	}))
	users := services.NewUserServiceWithPublisher(
		repositories.NewUserRepository(),
		eventsadapter.Publisher{Bus: bus},
	)
	routes.RegisterUserRoutes(app, handlers.NewUserHandler(users))
	// Journal and reading list share one in-memory store.
	shared := store.NewStore()
	modules.RegisterJournal(app, shared)
	modules.RegisterReadingList(app, shared)
	app.Hooks().OnPostShutdown(func(error) error { return bus.Close() })
	return app
}
