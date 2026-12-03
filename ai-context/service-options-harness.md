# Service options: clock, ID generator, logger

## Scope

`internal/shared/serviceopt` holds the functional options every application
service shares: an injectable clock (`WithClock`), ID generator
(`WithIDGenerator`), and logger (`WithLogger`). Services do not redefine them.
The package depends only on the standard library, so services can import it
without importing GORM or the database platform.

## Using it in a service

```go
type Service struct {
	repo ports.XRepository
	uow  ports.UnitOfWork
	deps serviceopt.Deps
}

func NewService(repo ports.XRepository, uow ports.UnitOfWork, opts ...serviceopt.Option) ports.XService {
	return &Service{repo: repo, uow: uow, deps: serviceopt.Apply(opts...)}
}
```

- Read `s.deps.Now()`, `s.deps.NewID()`, and `s.deps.Logger` instead of calling
  `time.Now()`, `rand.Text()`, or the global `slog` in a use case.
- `Apply` starts from `Defaults()` (`time.Now`, `rand.Text`, `slog.Default`),
  applies options in order (the last one wins), and ignores nil options and nil
  values, so a nil never clears a default.
- Keep the variadic `...serviceopt.Option` last so existing positional callers
  keep compiling. The tenant service re-exports `ServiceOption`, `WithClock`,
  `WithIDGenerator`, and `WithLogger` for its existing callers.
- Add a service-specific option only when it is not clock, ID, or logger. Define
  it in that service's package, not in `serviceopt`.
- Do not store a `context.Context` in `Deps`, and do not pass dependencies
  through context (see `goroutine-context-harness.md`).

## Testing

Inject a fixed clock and ID so assertions do not depend on the wall clock or
random IDs:

```go
svc := services.NewTenantService(auth, uow, repo,
	serviceopt.WithClock(func() time.Time { return fixed }),
	serviceopt.WithIDGenerator(func() string { return "item-1" }),
)
```

Assert that created records carry the injected ID and `CreatedAt`.

## Current adoption

Adopted: tenant `Service`, reading_list `TenantService`, todo `TenantService`.
Not yet: the core `UserService`/`TodoService`, journal, and in-memory
reading_list services still call `time.Now()` and `rand.Text()` directly, and
`UserService` logs with the global `slog`. Convert them the same way when they
need deterministic tests.
