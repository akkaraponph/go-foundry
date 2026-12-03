# Architecture and Go services

The project organizes application logic into Hexagonal Architecture (Ports and Adapters) modules inside a Go modular monolith. Inbound ports expose application services returning `mo.Result[T]`, outbound ports isolate storage and event publishing behind interfaces, and bootstrap functions wire concrete adapters explicitly. Domain types and application services remain independent of Fiber and GORM.

## Runtime entry points

| Entry point | What it wires |
| --- | --- |
| [`internal/adapters/bootstrap.BuildAPI`](../internal/adapters/bootstrap/tenant_api.go) | Dispatches HTTP startup by `cfg.RuntimeMode`: `legacy` (default) calls `NewAPI`; `tenant` calls `NewTenantAPI`. |
| [`internal/adapters/bootstrap.NewAPI`](../internal/adapters/bootstrap/api.go) | Legacy HTTP mode: Fiber v3 (`1 MiB` body limit, `10s` read/write timeouts, `30s` idle timeout), panic recovery, `helmet` security headers, `/healthz`, IP rate limiters (`300/min` global, `10/min` on `POST /users`), in-process `eventbus` + `user.created.v1` log observer, User HTTP routes on a dedicated in-memory store, and Journal + Reading List HTTP routes sharing one in-memory `store.Store`. |
| [`internal/adapters/bootstrap.NewTenantAPI`](../internal/adapters/bootstrap/tenant_api.go) | Tenant HTTP mode: validates JWT (`pkg/jwt`) and PostgreSQL (`database.VerifyTenantSchemaReady`), wires `tenanthttp` correlation ID + bearer JWT middleware, `/healthz` + `/readyz` DB probes, and `/workspaces` control-plane HTTP routes, omitting legacy unscoped routes. |
| [`internal/adapters/bootstrap.NewApp`](../internal/adapters/bootstrap/app.go) | In-process `Todo`, `Journal`, and `ReadingList` Go services backed by separate in-memory repositories on a single shared `store.Store` exposed as `app.UnitOfWork`. |

The HTTP server process starts at [`cmd/api`](../cmd/api/main.go), loads settings via [`internal/shared/configs.Load`](../internal/shared/configs/config.go), initializes the `zap`-backed `slog` logger and optional Loki sink via [`internal/platform/logging.New`](../internal/platform/logging/logging.go), and calls `bootstrap.BuildAPI`. Handlers bind and validate HTTP input, derive a 5-second timeout from `c.Context()`, call their inbound service port, and map errors to client-safe responses through [`internal/platform/httpresponse`](../internal/platform/httpresponse/response.go).

### Logical component boundary diagram

The diagram below shows logical package and port dependencies inside a single process (not physical deployment topology):

```mermaid
flowchart LR
  subgraph Delivery["Inbound Delivery"]
    API["cmd/api + bootstrap.NewAPI"]
    UserHTTP["adapters/http (Users)"]
    JournalHTTP["journal/adapters/handlers"]
    ReadingHTTP["reading_list/adapters/handlers"]
    GoCallers["bootstrap.NewApp (Go Callers)"]
  end

  subgraph Modules["Domain & Application Modules"]
    Core["modules/core (User, Todo)"]
    Journal["modules/journal"]
    Reading["modules/reading_list"]
    Tenant["modules/tenant (Workspaces & RBAC)"]
  end

  subgraph Outbound["Outbound Adapters & Platform"]
    MemStore["adapters/repositories + store.Store"]
    Events["adapters/events + platform/eventbus"]
    PG["platform/database (GORM, Migrations, RLS)"]
    TenantPG["tenant/adapters/repository"]
    ReadingPG["reading_list/adapters/postgres"]
  end

  API --> UserHTTP --> Core
  API --> JournalHTTP --> Journal
  API --> ReadingHTTP --> Reading
  GoCallers --> Core
  GoCallers --> Journal
  GoCallers --> Reading

  Core --> MemStore
  Core --> Events
  Journal --> MemStore
  Reading --> MemStore
  Tenant --> TenantPG --> PG
  Reading -. "TenantItemRepository" .-> ReadingPG --> PG
```

## Module and package layout

| Package tree | Role |
| --- | --- |
| [`internal/modules/core`](../internal/modules/core) | `User` and `Todo` entities (`domain`), `user.created.v1` event (`domain/events`), explicit inbound/outbound ports and `UnitOfWork` (`ports`), and `UserService` / `TodoService` (`services`). |
| [`internal/modules/journal`](../internal/modules/journal) | Self-contained journal module: `domain`, `ports`, `services`, in-memory repository (`adapters/repositories`), and Fiber HTTP handlers (`adapters/handlers`). |
| [`internal/modules/reading_list`](../internal/modules/reading_list) | Self-contained reading list module: `domain`, `ports` (`inbound.go`, `outbound.go`, `types.go`), `services`, in-memory repository (`adapters/repositories`), PostgreSQL RLS repository (`adapters/postgres`), and Fiber HTTP handlers (`adapters/handlers`). |
| [`internal/modules/tenant`](../internal/modules/tenant) | Workspace multi-tenancy control plane: `Workspace` and `Membership` domain rules (`owner`, `admin`, `member` roles and permissions), `ports` (`inbound.go`, `outbound.go`, `types.go`), application service, PostgreSQL repository (`adapters/repository`), and Fiber HTTP handlers (`adapters/handlers`). |
| [`internal/adapters`](../internal/adapters) | `bootstrap` (`BuildAPI`, `NewAPI`, `NewTenantAPI`, `NewApp`, and `bootstrap/modules`), `http` (`handlers`, `routes`, and `tenanthttp` middleware/helpers), `events` publisher/observer, and in-memory `repositories` (`UserRepository`, `modules/todo`, and `store`). |
| [`internal/platform`](../internal/platform) | Shared infrastructure: `database` (GORM pool, `WithinTx` / `WithinTenant`, models, `auto` + Goose migrations), `eventbus`, `httpresponse`, and `logging` (`zap` + optional Loki push sink). |
| [`internal/shared`](../internal/shared) | `configs` (Viper YAML + `.env`), typed `errors`, context `helpers` (correlation ID), `pagination` (`Normalize` and `SortedKeys`), and `transaction` (`Do` / `DoTenant` value-returning wrappers over `WithinTx` and `WithinTenant`). |
| [`pkg`](../pkg) | Standalone reusable packages with no internal dependencies: [`argon2id`](../pkg/argon2id/README.md) password hashing and [`jwt`](../pkg/jwt/README.md) HS256 token signing/verification. |

## Go service contracts

Application methods return `mo.Result[T]` (`github.com/samber/mo`) and use explicit domain-specific method names. Call `.Get()` to unpack `(T, error)` and match errors with `errors.Is` or `apperrors.Is`. Outbound repository ports return standard Go errors, converted at the service boundary via `mo.TupleToResult`.

| Module / Port | Input type | Service methods | Editable fields and validation |
| --- | --- | --- | --- |
| [`ports.UserService`](../internal/modules/core/ports/user_ports.go) | `ports.CreateUserInput` | `CreateUser`, `GetUserByID`, `ListUsers` | `Name` (required, 1 to 100 bytes trimmed) and `Email` (required, plain address up to 254 bytes, case-insensitively unique). |
| [`ports.TodoService`](../internal/modules/core/ports/todo.go) | `ports.TodoInput` | `CreateTodo`, `GetTodoByID`, `ListTodos`, `UpdateTodo`, `DeleteTodo` | `Title` required; `Description` optional; `Completed` boolean. |
| [`journalports.EntryService`](../internal/modules/journal/ports/ports.go) | `journalports.EntryInput` | `CreateJournalEntry`, `GetJournalEntryByID`, `ListJournalEntries`, `UpdateJournalEntry`, `DeleteJournalEntry` | `Title` and `Body` required (HTTP handler enforces max 200 and 10,000 bytes). |
| [`readingports.ItemService`](../internal/modules/reading_list/ports/inbound.go) | `readingports.ItemInput` | `CreateReadingListItem`, `GetReadingListItemByID`, `ListReadingListItems`, `UpdateReadingListItem`, `DeleteReadingListItem` | `Title` required; `URL` required absolute `http`/`https` URL with host and no credentials; `Read` boolean. |
| [`tenantports.WorkspaceService`](../internal/modules/tenant/ports/inbound.go) | `tenantports.AddMemberInput` | `EnsureProvisionedUser`, `Require`, `CreateWorkspace`, `ListWorkspaces`, `ListMembers`, `AddMember`, `ChangeMemberRole`, `RemoveMember`, `TransferOwnership` | Workspace `Name` required; roles `owner`, `admin`, `member`; single active owner invariant enforced under workspace row lock. |

Domain constructors trim surrounding whitespace from text fields. Update operations replace editable fields while preserving `ID` and `CreatedAt`. List methods normalize pages below 1 to `1`, default `pageSize` below 1 to `20`, cap `pageSize` at `100`, and order items by ascending ID.

Client-safe errors use [`internal/shared/errors`](../internal/shared/errors/errors.go) (`Invalid`, `NotFound`, `Conflict`, `Unauthenticated`, `PermissionDenied`, `Unavailable`, `Internal`) and preserve sentinel matching when wrapped with `Wrap`.

## In-memory transactions (`store.Store`)

Use `app.UnitOfWork.WithinTx` ([`ports.UnitOfWork`](../internal/modules/core/ports/unit_of_work.go)) when operations across repositories sharing one [`store.Store`](../internal/platform/database/store/memory_store.go) must commit or roll back together. Pass the callback's context to every participating call and return an error to roll back.

The store holds an exclusive write lock for the duration of `WithinTx`, hiding uncommitted mutations from concurrent readers and writers. Each repository registers inverse operations with `tx.Undo` inside `Store.Write`, and the store runs undo callbacks in reverse order on error, pre-commit context cancellation, or panic. Standalone writes execute as single-operation transactions. Nested transactions are rejected. In `NewAPI`, `Journal` and `ReadingList` share one store while `UserRepository` owns a separate store; in `NewApp`, `Todo`, `Journal`, and `ReadingList` share one store. All in-memory state resets when the process exits; see [ai-context/store-transactor-harness.md](../ai-context/store-transactor-harness.md).

## PostgreSQL persistence, migrations, and workspace multi-tenancy

[`internal/platform/database`](../internal/platform/database) provides durable PostgreSQL support via GORM and Goose:

1. **Two-step schema migrations** ([`migrations.Run`](../internal/platform/database/migrations/README.md)): Acquires a PostgreSQL advisory lock (`auto.LockID`), runs GORM `AutoMigrate` for additive model changes in [`database/models`](../internal/platform/database/models), and then applies versioned Goose SQL migrations in [`migrations/migrators/sql`](../internal/platform/database/migrations/migrators/sql) (`00001` baseline through `00004` tenant schema constraints and PostgreSQL Row-Level Security policies).
2. **Control-plane transactions** (`store.UnitOfWork.WithinTx` and `store.Work`): Used by [`internal/modules/tenant`](../internal/modules/tenant) to atomically create workspaces with an initial `owner` membership, lock workspace rows (`SELECT ... FOR UPDATE`) during membership and ownership changes, and audit authorization denials with `correlation_id`, `actor_id`, and `tenant_id`.
3. **Tenant-scoped RLS transactions** (`store.TenantUnitOfWork.WithinTenant` and `store.ScopedTx`): After `Authorizer.Require` returns a verified `tenant.Access`, `WithinTenant` opens a PostgreSQL transaction and binds `app.tenant_id` locally via `SELECT set_config('app.tenant_id', ?, true)`. Tenant repositories such as [`reading_list/adapters/postgres`](../internal/modules/reading_list/adapters/postgres/repository.go) call `store.ScopedTx(ctx, r.uow.DB(), tenantID)` (which refuses unscoped or mismatched-tenant contexts) and filter queries by `tenant_id` alongside PostgreSQL `ENABLE` / `FORCE ROW LEVEL SECURITY` policies.

### Service and repository layering

A service owns the transaction boundary; repositories only join it:

```text
Service    s.uow.WithinTx(ctx, func(txCtx) { ... })         // ports.UnitOfWork (adapter: *store.UnitOfWork)
             |- s.repo.GetMembership(txCtx, ...)
             `- s.repo.SaveMembership(txCtx, ...)
Repository conn, inTx, err := store.Work(txCtx, r.uow.DB())  // joins the open transaction
```

Tenant-scoped data uses the same shape with `ports.TenantUnitOfWork.WithinTenant(ctx, access, fn)` and `store.ScopedTx(txCtx, r.uow.DB(), tenantID)`. Services hold the port interface and never import the `store` adapter, so they stay independent of GORM and can use in-memory fakes. Repositories hold only their unit of work (not a separate `*gorm.DB`), so the connection they resolve always belongs to the transaction the service opened. `Work` falls back to a plain connection outside a callback and write methods reject that with `ErrMissingControlTx`; `ScopedTx` never falls back and returns `ErrMissingTenantScope`. Pass `txCtx`, not the outer `ctx`, to every call in the callback; do not nest transactions, start goroutines, or do external I/O inside it.

Integration tests in [`tests/integration`](../tests/integration) verify migrations, advisory locking, concurrent ownership transfers, and non-superuser (`NOBYPASSRLS`) tenant isolation when run with `-tags=integration` and `TEST_DATABASE_ADMIN_DSN`.

## User-created event

After `UserRepository.CreateUser` succeeds, `UserService.CreateUser` invokes its `UserCreatedPublisher` outbound port. [`internal/adapters/events.Publisher`](../internal/adapters/events/publisher.go) publishes `user.created.v1` carrying only `user_id` onto [`internal/platform/eventbus.Bus`](../internal/platform/eventbus/bus.go), where `LogUserCreated` writes a structured `user created` log entry with `event_id` and `user_id`.

Dispatch is synchronous and in-process (exact event-type subscribers first, then wildcard subscribers). Subscriber errors and panics are logged without aborting subsequent subscribers, and post-write publish failures are logged without failing user creation. `NewAPI` closes the bus in Fiber's `OnPostShutdown` hook after active requests drain; see [ai-context/internal-eventbus-harness.md](../ai-context/internal-eventbus-harness.md).
