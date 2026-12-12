# Architecture and Go services

The project organizes application logic into Hexagonal Architecture (Ports and Adapters) modules inside a Go modular monolith. Inbound ports expose application services returning `mo.Result[T]`, outbound ports isolate storage and event publishing behind interfaces, and bootstrap functions wire concrete adapters explicitly. Domain types remain independent of Fiber and GORM; application services hold the concrete `*store.UnitOfWork` (the single PostgreSQL transaction standard) and call only its `UnitOfWork` method.

## Runtime entry points

| Entry point | What it wires |
| --- | --- |
| [`internal/adapters/bootstrap.BuildAPI`](../../internal/adapters/bootstrap/tenant_api.go) | Validates `cfg.RuntimeMode` and calls `NewTenantAPI`. The only mode is `tenant`; `legacy` and unknown values are startup errors. |
| [`internal/adapters/bootstrap.NewTenantAPI`](../../internal/adapters/bootstrap/tenant_api.go) | Validates the JWT settings (`pkg/jwt`), builds the shared `runtime`, and wires Fiber v3 (`1 MiB` body limit, `10s` read/write timeouts, `30s` idle timeout), panic recovery, `helmet` headers, shared HTTP correlation middleware and tenant bearer JWT middleware, `/health` + `/readyz`, a `300/min` per-IP limiter, and the inbox, invitation, saved view, activity, `/workspaces`, todo, label, project, milestone, journal, and reading list routes. Closes the runtime (event bus, then pool) in `OnPostShutdown`. |
| [`internal/adapters/bootstrap.NewApp`](../../internal/adapters/bootstrap/app.go) | The same `runtime` for in-process Go callers: `Workspaces`, `Users`, `Todo`, `Labels`, `Projects`, `Journal`, and `ReadingList` services. Returns a startup error instead of falling back to another store; `Close()` releases the pool. |
| [`internal/adapters/bootstrap.newRuntime`](../../internal/adapters/bootstrap/runtime.go) | Opens the one connection pool, runs `database.VerifyTenantSchemaReady` (tables, finalized `tenant_id` columns, active-owner index, RLS policies, and a runtime role that is not superuser or `BYPASSRLS`), builds the event bus, and constructs every service and repository on one shared `store.UnitOfWork`. It never migrates. |

The HTTP server process starts at [`cmd/api`](../../cmd/api/main.go), loads settings via [`internal/shared/configs.Load`](../../internal/shared/configs/config.go), initializes the `zap`-backed `slog` logger and optional Loki sink via [`internal/platform/logging.New`](../../internal/platform/logging/logging.go), and calls `bootstrap.BuildAPI`. Handlers bind and validate HTTP input, derive a 5-second timeout from `c.Context()`, call their inbound service port, and map errors to client-safe responses through [`internal/platform/httpresponse`](../../internal/platform/httpresponse/response.go).

### Logical component boundary diagram

The diagram below shows logical package and port dependencies inside a single process (not physical deployment topology):

```mermaid
flowchart LR
  subgraph Delivery["Inbound Delivery"]
    API["cmd/api + bootstrap.NewTenantAPI"]
    TenantHTTP["tenant/adapters/handlers"]
    TodoHTTP["todo/adapters/handlers"]
    JournalHTTP["journal/adapters/handlers"]
    ReadingHTTP["reading_list/adapters/handlers"]
    GoCallers["bootstrap.NewApp (Go callers)"]
  end

  subgraph Modules["Domain & Application Modules"]
    Core["modules/core (User)"]
    Todo["modules/todo"]
    Journal["modules/journal"]
    Reading["modules/reading_list"]
    Tenant["modules/tenant (Workspaces & RBAC)"]
  end

  subgraph Outbound["Outbound Adapters & Platform"]
    UoW["platform/database/store.UnitOfWork"]
    Events["adapters/events + platform/eventbus"]
    PG["PostgreSQL (GORM, migrations, RLS)"]
  end

  API --> TenantHTTP --> Tenant
  API --> TodoHTTP --> Todo
  API --> JournalHTTP --> Journal
  API --> ReadingHTTP --> Reading
  GoCallers --> Core
  GoCallers --> Tenant
  GoCallers --> Todo
  GoCallers --> Journal
  GoCallers --> Reading

  Core --> UoW
  Tenant --> UoW
  Todo --> UoW
  Journal --> UoW
  Reading --> UoW
  Core --> Events
  UoW --> PG
```

## Module and package layout

| Package tree | Role |
| --- | --- |
| [`internal/modules/core`](../../internal/modules/core) | `User` and `Todo` entities (`domain`), `user.created.v1` event (`domain/events`), ports (`ports`), `UserService` (`services`), and the PostgreSQL `UserRepository` (`adapters/postgres`). |
| [`internal/modules/todo`](../../internal/modules/todo) | Workspace-scoped todos, labels, projects, and milestones. The services share the PostgreSQL adapter in `adapters/repositories` and use separate HTTP handlers. |
| [`internal/modules/journal`](../../internal/modules/journal) | Workspace-scoped journal entries: `domain`, `ports`, `TenantService`, PostgreSQL repository (`adapters/postgres`), and Fiber handlers (`adapters/handlers`). |
| [`internal/modules/reading_list`](../../internal/modules/reading_list) | Workspace-scoped reading list: `domain`, `ports`, `TenantService`, PostgreSQL repository (`adapters/postgres`), and Fiber handlers (`adapters/handlers`). |
| [`internal/modules/tenant`](../../internal/modules/tenant) | Workspace multi-tenancy control plane: `Workspace` and `Membership` domain rules (`owner`, `admin`, `member` roles and permissions), `ports` (`inbound.go`, `outbound.go`, `types.go`), application service, PostgreSQL repository (`adapters/repository`), and Fiber HTTP handlers (`adapters/handlers`). |
| [`internal/adapters`](../../internal/adapters) | `bootstrap` (`BuildAPI`, `NewTenantAPI`, `NewApp`, and the shared `runtime`), `http/utils` (correlation IDs, strict JSON, and pagination helpers), `http/middlewares` (JWT guard), and the `events` publisher/observer. |
| [`internal/platform`](../../internal/platform) | Shared infrastructure: `database` (GORM pool, `store.UnitOfWork` / `store.Work`, models, `auto` + Goose migrations), `eventbus`, `httpresponse`, and `logging` (`zap` + optional Loki push sink). |
| [`internal/shared`](../../internal/shared) | `configs` (Viper YAML + `.env`), typed `errors`, `helpers` (correlation IDs, service defaults/options, and tenant transaction scoping), and `pagination`. |
| [`pkg`](../../pkg) | Standalone reusable packages with no internal dependencies: [`argon2id`](../../pkg/argon2id/README.md) password hashing and [`jwt`](../../pkg/jwt/README.md) HS256 token signing/verification. |

## Go service contracts

Application methods return `mo.Result[T]` (`github.com/samber/mo`) and use explicit domain-specific method names. Call `.Get()` to unpack `(T, error)` and match errors with `errors.Is` or `apperrors.Is`. Outbound repository ports return standard Go errors, converted at the service boundary via `mo.TupleToResult`.

The project uses [`samber/mo`](https://github.com/samber/mo) v1.17.0 for existing application service results, [`samber/lo`](https://github.com/samber/lo) v1.53.0 for the shared HTTP response slice mapper, and [`samber/do`](https://github.com/samber/do) v2.1.0 for the todo repository provider at bootstrap. The injector stays inside `internal/adapters/bootstrap`; service and repository APIs remain explicit and container-free.

| Module / Port | Input type | Service methods | Editable fields and validation |
| --- | --- | --- | --- |
| [`ports.UserService`](../../internal/modules/core/ports/user_ports.go) | `ports.CreateUserInput` | `CreateUser`, `GetUserByID`, `ListUsers` | `Name` (required, 1 to 100 bytes trimmed) and `Email` (required, plain address up to 254 bytes, case-insensitively unique, enforced by a unique index on `lower(email)`). |
| [`todoports.TenantTodoService`](../../internal/modules/todo/ports/inbound.go) | `ports.TodoInput` | `Create`, `GetByID`, `List`, `Update`, `Delete` (each takes the actor and workspace) | `Title` required. Project and milestone assignments are optional. |
| [`todoports.TenantLabelService`](../../internal/modules/todo/ports/labels.go) | Label name and scoped IDs | Label CRUD and todo association operations | Workspace-local case-insensitive names and idempotent association writes. |
| [`todoports.TenantProjectService`](../../internal/modules/todo/ports/projects.go) | `ProjectInput`, `MilestoneInput` | Project and milestone CRUD | A milestone belongs to a workspace project. |
| [`journalports.TenantEntryService`](../../internal/modules/journal/ports/ports.go) | `journalports.EntryInput` | `Create`, `GetByID`, `List`, `Update`, `Delete` | `Title` and `Body` required (HTTP handler enforces max 200 and 10,000 bytes). |
| [`readingports.TenantItemService`](../../internal/modules/reading_list/ports/inbound.go) | `readingports.ItemInput` | `Create`, `GetByID`, `List`, `Update`, `Delete` | `Title` required; `URL` required absolute `http`/`https` URL with host and no credentials; `Read` boolean. |
| [`tenantports.WorkspaceService`](../../internal/modules/tenant/ports/inbound.go) | `tenantports.AddMemberInput` | `EnsureProvisionedUser`, `Require`, `CreateWorkspace`, `ListWorkspaces`, `ListMembers`, `AddMember`, `ChangeMemberRole`, `RemoveMember`, `TransferOwnership` | Workspace `Name` required; roles `owner`, `admin`, `member`; single active owner invariant enforced under workspace row lock. |

Domain constructors trim surrounding whitespace from text fields. Update operations replace editable fields while preserving `ID` and `CreatedAt`. List methods normalize pages below 1 to `1`, default `pageSize` below 1 to `20`, cap `pageSize` at `100`, and default to ascending ID for todos. Inbox, view and activity pages sort newest first.

Client-safe errors use [`internal/shared/errors`](../../internal/shared/errors/errors.go) (`Invalid`, `NotFound`, `Conflict`, `Unauthenticated`, `PermissionDenied`, `Unavailable`, `Internal`) and preserve sentinel matching when wrapped with `Wrap`.

## PostgreSQL transactions, migrations, and multi-tenancy

`*store.UnitOfWork` ([`internal/platform/database/store`](../../internal/platform/database/store/unit_of_work.go)) is the only transaction standard. There is no in-memory store and no process-local lock: concurrency control across instances comes from PostgreSQL.

### Layering

A service owns the transaction boundary and repositories join it:

```text
Service     s.uow.UnitOfWork(ctx, func(txCtx) error {                 // s.uow is *store.UnitOfWork
              txCtx, err := helpers.BindTenant(txCtx, s.uow, access) //   tenant-scoped use cases only
              s.repo.Get(txCtx, ...); s.repo.Update(txCtx, ...)         //   always txCtx
            })
Repository  conn, inTx, err := store.Work(txCtx, r.uow.DB())          // joins the open transaction
            helpers.RequireTenant(txCtx, r.uow.DB(), tenantID)      //   tenant-scoped repositories
```

- Services hold the concrete `*store.UnitOfWork`, never call GORM or `store.Work`, and assign results only on success, so a rolled-back transaction returns no value. Because the transactor wraps a live `*gorm.DB`, services are verified against real PostgreSQL in `tests/integration`.
- Repositories hold only the unit of work, so the handle they resolve always belongs to the service's transaction. `Work` returns a plain connection outside a transaction, so writes and every tenant-scoped operation check `inTx` and fail closed (`ErrMissingControlTx`, `ErrMissingTenantScope`).
- `UnitOfWork` rolls back on callback error, panic, or cancellation (even if the callback returned `nil`), propagates commit errors, and rejects nesting (`ErrNestedTransaction`). `Work` rejects a context whose transaction ended (`ErrTransactionClosed`) and a handle from another pool (`ErrWrongDatabase`).
- Pass `txCtx`, not the outer `ctx`, to every call in the callback; do not nest transactions, start goroutines, or do external I/O inside it. Publish events after the transaction commits.
- Read-modify-write uses database concurrency control, not a process mutex: conditional `UPDATE ... WHERE tenant_id = ? AND id = ?` (a concurrent delete reports not found instead of resurrecting the row), `SELECT ... FOR UPDATE` on the workspace row for membership and ownership changes, and unique indexes such as `lower(email)`.

### Tenant scoping and Row-Level Security

After `Authorizer.Require` returns a verified `tenant.Access`, the service opens its transaction and calls [`helpers.BindTenant`](../../internal/shared/helpers/tenant_scope.go), which sets the transaction-local `app.tenant_id` with `SELECT set_config('app.tenant_id', ?, true)` **inside that same transaction** and returns a context carrying the scope. It fails closed for a canceled context, blank access, no transaction, a closed or foreign transaction, and a transaction already bound to another tenant. Repositories still filter every query by `tenant_id` (defense in depth) alongside PostgreSQL `ENABLE` / `FORCE ROW LEVEL SECURITY` policies, and `RequireTenant` rejects a repository call whose tenant differs from the bound one. Because the setting is transaction-local, a pooled connection never carries a tenant into its next use.

### Todo organization

Labels have a case-folded unique index per workspace. The association key is
`(tenant_id, todo_id, label_id)`, and both foreign keys include `tenant_id`.
An attach uses PostgreSQL `ON CONFLICT DO NOTHING`. Both attachment operations
lock the referenced todo and label until the transaction commits. Deleting a
label or todo cascades to its associations.

Projects and milestones use composite workspace foreign keys. A todo's
milestone foreign key includes its project ID. Todo assignment takes key-share
locks in project-then-milestone order. When an update changes assignments, a
conditional write checks that the previous assignment still holds. An update
with both fields omitted preserves their current database values. Deleting a
milestone sets only the todo's milestone column to null. Deleting a project
clears both todo columns in a trigger and cascades to the project's milestones.

### Schema, migrations, and startup readiness

1. **Two-step schema migrations** ([`migrations.Run`](../../internal/platform/database/migrations/README.md)): acquires a PostgreSQL advisory lock, runs GORM `AutoMigrate` for additive model changes in [`database/models`](../../internal/platform/database/models), then applies Goose SQL migrations in [`migrations/migrators/sql`](../../internal/platform/database/migrations/migrators/sql) (`00001` baseline through `00007`, including label, project, and milestone integrity and RLS). Run it as a deployment step with a schema-owning role; the API never migrates.
2. **Control plane:** [`internal/modules/tenant`](../../internal/modules/tenant) creates workspaces with an initial `owner` membership atomically, locks workspace rows during membership and ownership changes, and logs authorization denials with `correlation_id`, `actor_id`, and `tenant_id`.
3. **Readiness:** `database.VerifyTenantSchemaReady` runs at startup (see `newRuntime`). Connection pools are opened once at startup, owned by the runtime, and closed on shutdown or `App.Close`.

Integration tests in [`tests/integration`](../../tests/integration) run with `-tags=integration` and `TEST_DATABASE_ADMIN_DSN` against PostgreSQL 18 or newer using a non-owner, non-`BYPASSRLS` runtime role. They cover migrations, commit/rollback/panic/cancellation/commit-time errors, nested, closed and foreign handles, lost-update protection, concurrent ownership transfers and email uniqueness, tenant scoping and RLS denial across tenants, pooled connection reuse, and persistence across `NewApp` instances.

## User-created event

The shared runtime configures `UserService.CreateUser` to persist the user and a `user.created.v1` outbox record in the same unit of work. Other service constructors can omit the outbox. Only after the transaction commits does the service invoke its configured `UserCreatedPublisher` outbound port (outside the transaction callback), with a context detached from request cancellation and bounded to 5 seconds. [`internal/adapters/events.Publisher`](../../internal/adapters/events/publisher.go) publishes `user.created.v1` carrying only `user_id` onto [`internal/platform/eventbus.Bus`](../../internal/platform/eventbus/bus.go), where `LogUserCreated` writes a structured `user created` log entry with `event_id` and `user_id`.

The outbox record alone does not deliver an event to a broker. The [optional application CDC relay](../../cmd/tools/README.md#optional-pgstream-outbox-relay) and the [separate proof stack](../../cmd/tools/pgstream/README.md) have distinct setups and documented delivery limitations.

Dispatch is synchronous and in-process (exact event-type subscribers first, then wildcard subscribers). Subscriber errors and panics are logged without aborting subsequent subscribers, and post-commit publish failures are logged without failing the already committed creation. The runtime closes the bus, then the connection pool, in Fiber's `OnPostShutdown` hook (or `App.Close`) after active requests drain; see [ai-context/internal-eventbus-harness.md](../../ai-context/internal-eventbus-harness.md).

## Collaboration transactions

The runtime and in-process app share the same repositories and unit of work.
The tenant inbox handles workspace grants and recipient data. Todo services
handle recurrence, activity, comments, search and saved views. See the
[HTTP contract](../http-api.md#workspace-invitations) for the exact transitions.

### Invitations and inbox

Recipients can lack a membership, so `invitations` and `notifications` are
control-plane tables like memberships. A provisioned JWT establishes identity.
Notification reads and updates always include the recipient. Invitation
management requires the existing member-add permission. Recipient actions
match the invited user, workspace and invitation. They acquire the workspace
lock before the invitation lock, matching the membership lifecycle. Grant
validation uses the sender's current active role and the existing add rules.
A partial unique index permits one pending invitation per workspace and user.
The service compares the injected clock to the deadline after locking.
Lists derive expiry without jobs. Reinviting retires the expired row before
inserting its replacement. Member removal invalidates outstanding grants.

The existing outbox captures user creation for integration. There is no
collaboration relay to run. Each invitation transition or todo activity inserts
its notification directly in the same PostgreSQL transaction. The unique key
is recipient, event type and source ID (invitation ID or activity ID).
A duplicate key does nothing, including when the original has been read.
A failure aborts the originating action. Retrying a rolled-back transaction
can safely create its rows. There is no worker, acknowledgment protocol,
external delivery guarantee or ordering across transactions. The inbox stores
only IDs and type/timestamps, so resource reads still require normal authorization.

### Todo lifecycle and views

New tenant tables `todo_activities` and `todo_views` use the same tenant
binding, explicit predicates and RLS policy as todos. Updates acquire requested
assignee and parent locks before the todo row lock. Completion compares the
locked before-image to the saved row. The same transaction inserts the child,
copies labels with tenant-scoped INSERT SELECT, and records the successor ID
on the parent's completion activity. A partial unique index limits each parent
to one such record. The marker survives deletion of the child and disappears
with the parent. Assignment changes and comments use activity IDs as event IDs.

A view stores validated filters as JSONB. Creator and shared visibility are
checked inside the tenant. The transaction holds an active membership lock
and reads the current role. It locks the view during execution and checks
referenced rows under key-share locks. Deleted associations leave a repairable
view. Direct and saved queries use the same predicate builder, filtered count
and fixed sort expressions. Label matching uses EXISTS to preserve cardinality.
The default tenant/ID index and tenant/label/todo index support narrowing.
Literal substring matching evaluates the remaining rows. Additional sort work
and scans are possible for large workspaces.
