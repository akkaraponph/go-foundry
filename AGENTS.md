# Agent instructions

## Project state

This repository is a Go 1.27 modular monolith using Hexagonal Architecture
(Ports and Adapters). It provides:

- A runnable Fiber v3 HTTP API in `cmd/api` (`bootstrap.BuildAPI`) with two
  runtime modes (`APP_RUNTIME_MODE`):
  - `legacy` (default, `bootstrap.NewAPI`): serves `/healthz`, `/users`,
    `/journal-entries`, and `/reading-list-items` with in-memory persistence and
    synchronous `user.created.v1` event dispatch.
  - `tenant` (`bootstrap.NewTenantAPI`): requires PostgreSQL schema/RLS
    readiness and bearer JWT configuration, serves `/healthz` and `/readyz`,
    and mounts authenticated `/workspaces` multi-tenant endpoints while omitting
    unscoped legacy routes.
- An in-process Go service bundle in `internal/adapters/bootstrap.NewApp`
  exposing `Todo`, `Journal`, and `ReadingList` on a shared in-memory
  `store.Store` transactor.
- PostgreSQL/GORM persistence infrastructure (`internal/platform/database`),
  two-step schema migrations (`auto` + Goose SQL), workspace multi-tenancy and
  RBAC control-plane services (`internal/modules/tenant`), and tenant-scoped
  Row-Level Security (RLS) repositories (`internal/modules/reading_list/adapters/postgres`),
  exercised by unit and `//go:build integration` tests.

Inspect the working tree before implementing a task so edits match current
files rather than assumptions:

```text
cmd/api/                          HTTP server entry point
cmd/tools/                        local Docker Compose stacks (PostgreSQL, Loki/Alloy/Grafana, Redpanda)
internal/adapters/bootstrap/      dependency construction (BuildAPI, NewAPI, NewTenantAPI, NewApp) and modules/
internal/adapters/http/           user HTTP handlers/routes (+ handlers/dto) and tenanthttp/ (correlation ID, bearer JWT, strict JSON)
internal/adapters/repositories/   in-memory UserRepository, modules/todo/, and shared store/ transactor
internal/adapters/events/         user.created.v1 publisher and structured-log observer
internal/modules/core/domain/     User and Todo entities, validation, and domain/events/
internal/modules/core/ports/      User, Todo, and UnitOfWork inbound and outbound ports
internal/modules/core/services/   User and Todo use cases returning mo.Result[T]
internal/modules/journal/         self-contained module: domain, ports, services, adapters/{repositories,handlers}
internal/modules/reading_list/    self-contained module: domain, ports, services, adapters/{repositories,postgres,handlers}
internal/modules/tenant/          workspace multi-tenancy & RBAC: domain, ports, services, adapters/{repository,handlers}
internal/platform/database/       GORM pool, ClassifyError, store/ (in-memory Store + PostgreSQL WithinTx/WithinTenant transactors), models/, and migrations/ (auto/ + migrators/sql/)
internal/platform/eventbus/       synchronous in-process publish/subscribe bus
internal/platform/httpresponse/   JSON response envelope, MapSlice/PageMapped list helpers, and apperrors-to-HTTP status mapping
internal/platform/logging/        zap-backed slog logger and optional batched Grafana Loki sink
internal/shared/                  configs/ (Viper + .env), errors/, helpers/, pagination/, serviceopt/ (WithClock, WithIDGenerator, WithLogger), transaction/ (Do, DoTenant)
pkg/                              reusable standalone packages (argon2id/, jwt/)
docs/                             tracked developer, architecture, and HTTP API documentation
tests/integration/                PostgreSQL + RLS integration tests (-tags=integration)
```

Create only the directories and files needed for the current task. Keep the
domain and application layers independent of Fiber, GORM, and HTTP concerns.
Keep handlers thin, define interfaces where they are consumed, name port
methods explicitly by domain resource (such as `CreateUser`, `CreateTodo`,
`CreateJournalEntry`, `CreateReadingListItem`), and wire dependencies
explicitly in bootstrap code.

## Project guidance

Task-specific guidance lives in `ai-context/`. Read only the files that match
the task before editing:

| Task | Read |
| --- | --- |
| HTTP handlers, routes, middleware, DTOs, Fiber behavior | `ai-context/fiberv3-harness.md` |
| PostgreSQL, GORM, queries, migrations, DB performance | `ai-context/gorm-harness.md` |
| In-memory repositories, `WithinTx`, the shared `store` transactor | `ai-context/store-transactor-harness.md` |
| The current `user.created.v1` event, its publisher port and observer | `ai-context/internal-eventbus-harness.md` |
| The in-process event bus (`internal/platform/eventbus`; harness examples use `pkg/eventbus`) | `ai-context/inmemory-eventbus-harness.md` |
| Event design in general: delivery guarantees, outbox, broker choice | `ai-context/eda-harness.md` |
| Durable background jobs with River Queue (OSS only, no River Pro) | `ai-context/riverqueue-harness.md` |
| Goroutines, concurrency, and `context.Context` flow across layers | `ai-context/goroutine-context-harness.md` |
| Service constructor options: injectable clock, ID generator, logger (`internal/shared/serviceopt`) | `ai-context/service-options-harness.md` |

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

## In-memory store and transactions

The in-memory repositories share state across requests, so these rules prevent
data races and lost updates. Details are in
`ai-context/store-transactor-harness.md`.

1. Application code and services use only `ports.UnitOfWork.WithinTx`.
   `store.Store.Read`, `Store.Write`, and `Tx.Undo` are for repository
   implementations only.
2. A repository touches its maps only inside `Store.Read` (reads) or
   `Store.Write` (mutations). Keep a check and the write it guards, such as a
   uniqueness check and the insert, in the same `Write` callback. Register an
   inverse with `tx.Undo` immediately after each mutation.
3. Each repository call is atomic on its own; the gap between two calls is
   not. When a write depends on an earlier read (read-modify-write, check then
   create), run both inside one `WithinTx`.
4. Inside `WithinTx`, pass the callback's context to every call. A call made
   with the parent context runs outside the transaction and deadlocks waiting
   for its lock. Do not nest `WithinTx`, start goroutines, or do external I/O
   in the callback; publish events after it commits.
5. Only repositories built on the same `store.Store` join one transaction. In
   `NewAPI`, `Journal` and `ReadingList` share one store while `UserRepository`
   has its own store; in `NewApp`, `Todo`, `Journal`, and `ReadingList` share
   one store.
6. Store and return values, not pointers or shared slices and maps, so callers
   cannot mutate repository state outside the lock.
7. These locks cover one process and are not durable. Multiple instances or a
   database need database transactions and constraints instead.
8. Run `go test -race` for any change to a repository or the store, and add a
   concurrent test when changing locking or check-then-write logic.

## PostgreSQL transactions, migrations, and tenant isolation

Details live in `ai-context/gorm-harness.md` and
`internal/platform/database/migrations/README.md`.

1. Layering: a service owns the transaction boundary through a port
   (`ports.UnitOfWork.WithinTx` for control-plane data,
   `ports.TenantUnitOfWork.WithinTenant` for tenant-scoped data, usually via
   `transaction.Do` / `transaction.DoTenant`) and runs every repository call of
   one use case inside that callback with the callback's `txCtx`. Services
   depend on the port and never import `internal/platform/database/store`.
   A PostgreSQL repository holds only its unit of work (`uow`) and never a
   separate `*gorm.DB`, so its handle always matches the transaction's.
2. Control-plane PostgreSQL repositories (`internal/modules/tenant/adapters/repository`)
   hold a `*store.UnitOfWork` and resolve connections with
   `store.Work(ctx, r.uow.DB())`. Outside a callback `Work` returns a plain
   connection; write methods require `inTx` and return `store.ErrMissingControlTx`.
3. Tenant-scoped PostgreSQL repositories (`internal/modules/reading_list/adapters/postgres`,
   `internal/modules/todo/adapters/postgres`) hold a `*store.TenantUnitOfWork`
   and require an active `WithinTenant(ctx, access, fn)` transaction, which
   binds transaction-local `app.tenant_id` via `set_config`. They obtain their
   `*gorm.DB` handle via `store.ScopedTx(ctx, r.uow.DB(), tenantID)`, which never
   falls back to the root connection (`store.ErrMissingTenantScope`), while still
   filtering by `tenant_id` in queries (defense in depth with RLS). Neither
   `WithinTx` nor `WithinTenant` allows nested transactions; do not start
   goroutines or do external I/O in the callback.
4. Schema changes run in two steps via `migrations.Run(ctx, db)` under a single
   PostgreSQL advisory lock: GORM `AutoMigrate` (`migrations/auto`) for additive
   model tables/columns/indexes, followed by Goose SQL files
   (`migrations/migrators/sql`) for constraints, backfills, and RLS policies.
   Never create a model table in a Goose SQL file.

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
TEST_DATABASE_ADMIN_DSN="postgres://hexagonal:<password>@127.0.0.1:5432/hexagonal?sslmode=disable" \
  go test -tags=integration -count=1 ./tests/integration/...
```

Run configured linters and relevant integration tests when available. Report
checks that cannot meaningfully run instead of claiming they passed. Report the
files changed, the checks actually run and their results, and any remaining
limitations.
