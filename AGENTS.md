# Agent instructions

## Project state

This repository is a Go 1.27 modular monolith using Hexagonal Architecture
(Ports and Adapters), backed by PostgreSQL. It provides:

- A runnable Fiber v3 HTTP API in `cmd/api` (`bootstrap.BuildAPI` ->
  `bootstrap.NewTenantAPI`). `tenant` is the only runtime mode
  (`APP_RUNTIME_MODE`): it requires PostgreSQL schema/RLS readiness and bearer
  JWT configuration, serves `/health` and `/readyz`, and mounts authenticated
  `/workspaces` endpoints, including workspace-scoped todos, journal entries,
  and reading list items. The old in-memory `legacy` mode and its unscoped
  routes were removed; configuring it is a startup error.
- An in-process Go service bundle, `bootstrap.NewApp(ctx, cfg, logger)`
  (`(*App, error)`, `Close()`), exposing `Workspaces`, `Users`, `Todo`,
  `Journal`, and `ReadingList` on one shared `*store.UnitOfWork`. Both entry
  points are built from the same `runtime` (`internal/adapters/bootstrap/runtime.go`).
- PostgreSQL/GORM persistence infrastructure (`internal/platform/database`),
  two-step schema migrations (`auto` + Goose SQL), workspace multi-tenancy and
  RBAC control-plane services (`internal/modules/tenant`), and tenant-scoped
  Row-Level Security (RLS) repositories for Todo, Journal and Reading List,
  exercised by unit and `//go:build integration` tests.

Inspect the working tree before implementing a task so edits match current
files rather than assumptions:

```text
cmd/api/                          HTTP server entry point
cmd/tools/                        local Docker Compose stacks (PostgreSQL, Loki/Alloy/Grafana, Redpanda)
internal/adapters/bootstrap/      dependency construction (BuildAPI, NewTenantAPI, NewApp, shared runtime)
internal/adapters/http/           middlewares/ and utils/ (shared HTTP middleware and request helpers)
internal/adapters/events/         user.created.v1 publisher and structured-log observer
internal/modules/core/domain/     User and Todo entities, validation, and domain/events/
internal/modules/core/ports/      User ports and todo input/error contracts
internal/modules/core/services/   UserService (unit of work + post-commit event)
internal/modules/core/adapters/   postgres/ user repository
internal/modules/journal/         workspace-scoped module: domain, ports, services, adapters/{postgres,handlers}
internal/modules/reading_list/    workspace-scoped module: domain, ports, services, adapters/{postgres,handlers}
internal/modules/todo/            workspace-scoped module: ports, services, adapters/{postgres,handlers}
internal/modules/tenant/          workspace multi-tenancy & RBAC: domain, ports, services, adapters/{repository,handlers}
internal/platform/database/       GORM pool, ClassifyError, store/ (PostgreSQL UnitOfWork and Work), models/, and migrations/ (auto/ + migrators/sql/)
internal/platform/eventbus/       synchronous in-process publish/subscribe bus
internal/platform/httpresponse/   JSON response envelope, MapSlice/PageMapped list helpers, and apperrors-to-HTTP status mapping
internal/platform/logging/        zap-backed slog logger and optional batched Grafana Loki sink
internal/shared/                  configs/ (Viper + .env), errors/, helpers/ (WithClock, WithIDGenerator, WithLogger, BindTenant, RequireTenant), pagination/
pkg/                              reusable standalone packages (argon2id/, jwt/)
docs/                             tracked developer, architecture, and HTTP API documentation
tests/integration/                PostgreSQL + RLS integration tests (-tags=integration)
```

Create only the directories and files needed for the current task. Keep the
domain layer independent of Fiber, GORM, and HTTP concerns, and application
services independent of Fiber and HTTP. Services hold the concrete
transactor from `internal/platform/database/store` (see the transaction
sections below) but never call GORM directly.
Keep handlers thin, define interfaces where they are consumed, name port
methods explicitly by domain resource (such as `CreateUser`, `CreateTodo`,
`CreateJournalEntry`, `CreateReadingListItem`), and wire dependencies
explicitly in bootstrap code.

## Project guidance

Task-specific guidance lives in `ai-context/`. Read only the files that match
the task before editing:

| Task | Read |
| --- | --- |
| Module boundaries, domain/ports/services/adapters, adding a business feature | `ai-context/module-harness.md` |
| HTTP handlers, routes, middleware, DTOs, Fiber behavior | `ai-context/fiberv3-harness.md` |
| PostgreSQL, GORM, queries, migrations, DB performance | `ai-context/gorm-harness.md` |
| `UnitOfWork`, `store.Work`, tenant scoping (`helpers.BindTenant`), transactions in services and repositories | `ai-context/store-transactor-harness.md` |
| The current `user.created.v1` event, its publisher port and observer | `ai-context/internal-eventbus-harness.md` |
| The in-process event bus (`internal/platform/eventbus`; harness examples use `pkg/eventbus`) | `ai-context/inmemory-eventbus-harness.md` |
| Event design in general: delivery guarantees, outbox, broker choice | `ai-context/eda-harness.md` |
| Durable background jobs with River Queue (OSS only, no River Pro) | `ai-context/riverqueue-harness.md` |
| Goroutines, concurrency, and `context.Context` flow across layers | `ai-context/goroutine-context-harness.md` |
| Shared helpers (`internal/shared/helpers`) | `ai-context/helpers-harness.md` |

- If Fiber is used, use Fiber v3 APIs and verify them against the version
  selected in `go.mod`.
- These harnesses are engineering guidance, not proof that every dependency or
  example path exists. Check `go.mod` and the actual source before applying
  examples or commands (`gorm.io/gorm`, `gorm.io/driver/postgres`, and
  `github.com/pressly/goose/v3` are in `go.mod`; River Queue is not installed).
  When a harness disagrees with the source, report the discrepancy instead of
  silently changing either.

## Configuration and artifacts

- Copy `config.example.yaml` to `config.yaml` or `.env.example` to `.env` for
  local API configuration (`APP_*` environment variables override `.env`, which
  overrides `config.yaml`; `HTTP_ADDR` is also supported). For local Docker
  Compose services under `cmd/tools/`, copy `cmd/tools/env.example` to `.env`
  and set non-empty passwords. Keep real secrets in untracked local files.
- Durable engineering documentation belongs in `README.md` and `docs/`. Keep
  temporary agent plans, specs, and working notes inside gitignored
  `.panda-suite/`.
- When Panda skills are available in the host: make small, clear edits
  directly; use `panda-requirements` or `panda-plan` when scope or task
  ordering is unclear, `panda-debugger` for root-cause bug investigation,
  `panda-review` for diff review, and `panda-write` for developer docs.

## Working conventions

1. Inspect existing code, tests, and repository status before editing. Preserve
   user changes and keep edits within the requested scope.
2. Implement the smallest complete behavior. Preserve existing public API and
   data contracts unless the task explicitly changes them.
3. Pass `context.Context` as the first parameter along the whole chain:
   handler (derive a timeout from `c.Context()`) -> service -> transactor ->
   repository -> publisher. Do not create `context.Background()` below `main`,
   bootstrap, or tests, and do not store contexts in structs. Bound database
   and network work, retries, and concurrency. Do not retain a Fiber request
   context after its handler returns. Start a goroutine only with an owner
   that can cancel and wait for it; see
   `ai-context/goroutine-context-harness.md`.
4. Keep HTTP request/response shapes in each handler package's `dto` subpackage
   and write list responses with `httpresponse.PageMapped` /
   `PageMappedWithCount` (see `ai-context/fiberv3-harness.md`).
   Validate untrusted input at the transport boundary. Keep domain errors
   independent of HTTP status codes, and map them to safe client responses in
   the HTTP adapter (`internal/shared/errors` and
   `internal/platform/httpresponse`). Do not log secrets or expose internal
   errors to clients.
5. Add focused tests for changed behavior and important failure paths. Use
   integration tests (`tests/integration/`, `-tags=integration`) when
   PostgreSQL, migrations, or RLS behavior is essential to verify the change.
   Do not weaken tests to accommodate an incorrect change.
6. Avoid new dependencies, infrastructure, abstractions, and unrelated
   refactors unless the task requires them.

## PostgreSQL transactions, migrations, and tenant isolation

`*store.UnitOfWork` is the single transaction standard; there is no in-memory
store, no process-local lock, and no `Tx.Undo`. Details live in
`ai-context/store-transactor-harness.md`, `ai-context/gorm-harness.md`, and
`internal/platform/database/migrations/README.md`.

1. Layering: a service owns the transaction boundary by holding the concrete
   `*store.UnitOfWork` and calling `uow.UnitOfWork(ctx, func(txCtx) error {...})`
   directly, with a result variable assigned only on success. It runs every
   repository call of one use case inside that callback with the callback's
   `txCtx`. Services never call GORM or `store.Work`. Because the transactor
   wraps a live `*gorm.DB`, services are verified by the `tests/integration`
   suite rather than fake unit tests. A PostgreSQL repository holds only its
   unit of work (`uow`), never a separate `*gorm.DB`, so its handle always
   matches the transaction's.
2. Repositories resolve their connection with `store.Work(ctx, r.uow.DB())` and
   check the returned `inTx`: writes and every tenant-scoped operation require
   a transaction and fail closed (`store.ErrMissingControlTx`,
   `helpers.ErrMissingTenantScope`) instead of using the root connection.
3. Tenant-scoped use cases (Todo, Journal, Reading List) authorize first with
   `Authorizer.Require`, then open the unit of work and call
   `helpers.BindTenant(txCtx, s.uow, access)` as its first step. It binds
   transaction-local `app.tenant_id` via `set_config` inside the service's
   transaction (it never opens a nested one) and returns the context to pass on.
   Tenant repositories call `helpers.RequireTenant(ctx, r.uow.DB(), tenantID)`
   and still filter every query by `tenant_id` (defense in depth with RLS).
4. `UnitOfWork` rejects nesting, rolls back on error, panic and cancellation,
   and returns commit errors. Do not start goroutines or do external I/O in the
   callback; publish events after it commits, and never turn a committed write
   into a failure because publication failed.
5. Read-modify-write needs database concurrency control: conditional updates
   (`WHERE tenant_id = ? AND id = ?` with a `RowsAffected` check), row locks
   (`SELECT ... FOR UPDATE`), and unique constraints. A process mutex is not a
   substitute across instances. Test concurrent sessions.
6. Schema changes run in two steps via `migrations.Run(ctx, db)` under a single
   PostgreSQL advisory lock: GORM `AutoMigrate` (`migrations/auto`) for additive
   model tables/columns/indexes, followed by Goose SQL files
   (`migrations/migrators/sql`) for constraints, backfills, and RLS policies.
   Never create a model table in a Goose SQL file, and never auto-migrate at
   API startup; startup only verifies readiness.

## Verification and reporting

For Go changes, run `gofmt` on changed Go files, then run the applicable checks
from the repository root:

```sh
go vet ./...
go build ./...
go test -count=1 ./...
go test -race -count=1 ./...
```

When changing database models, migrations, tenant services, or PostgreSQL
repositories, also run the integration suite against a test PostgreSQL instance:

```sh
TEST_DATABASE_ADMIN_DSN="postgres://hexagonal:<password>@127.0.0.1:5432/hexagonal_test?sslmode=disable" \
  go test -tags=integration -count=1 ./tests/integration/...
```

Run configured linters and relevant integration tests when available. Report
checks that cannot meaningfully run instead of claiming they passed. Report the
files changed, the checks actually run and their results, and any remaining
limitations.
