# go-foundry

Go 1.27 modular monolith built with Hexagonal Architecture (Ports and Adapters), Fiber v3, `samber/mo`, Zap/Slog, and GORM/PostgreSQL.

## Run the API

```sh
go run ./cmd/api
```

The server listens on `:3000` by default. Configuration loads from an optional
`.env` file (`APP_ENV_FILE`) and an optional `config.yaml` (`APP_CONFIG_FILE`) in
the working directory. Copy `.env.example` or `config.example.yaml` to get
started. Shell environment variables override `.env`, which overrides
`config.yaml`. Set `APP_HTTP_ADDR` or `HTTP_ADDR` (`APP_HTTP_ADDR` wins when both
are set):

```sh
APP_HTTP_ADDR=:8080 go run ./cmd/api
```

Invalid configuration stops startup immediately.

The API requires PostgreSQL 18 or newer with a UTF-8 database. Workspace resources use a tenant-scoped database connection.
Set
`APP_DATABASE_DSN` (a runtime role that is neither the table owner, a
superuser, nor `BYPASSRLS`) and the `APP_JWT_*` settings (see `.env.example`),
and run the migrations first (below). Startup fails with a descriptive error
when the configuration is invalid, the database is unreachable, the schema or
row-level-security policies are missing, or the role would bypass RLS; the
server never migrates the schema itself and never falls back to another store.

| Method | Path | Purpose |
| --- | --- | --- |
| GET | `/health`, `/readyz` | Liveness and database readiness (no authentication) |
| POST, GET | `/workspaces` | Create a workspace; list the caller's workspaces |
| GET, POST | `/workspaces/:workspaceID/members` | List members; add a member |
| PATCH, DELETE | `/workspaces/:workspaceID/members/:userID` | Change a role; remove a member |
| POST | `/workspaces/:workspaceID/ownership-transfers` | Transfer ownership |
| GET, POST | `/workspaces/:workspaceID/invitations` | All workspace invitations or a new invitation (`201`) |
| GET | `/invitations` | My pending invitations |
| POST | `/workspaces/:workspaceID/invitations/:invitationID/accept`, `/decline`, `/revoke` | Resolved invitation |
| GET | `/notifications` | My notifications, optionally filtered by `read` |
| PATCH | `/notifications/:notificationID/read` | Mark one read (`204`) |
| POST | `/notifications/read-all` | Mark all read (`204`) |
| POST | `/workspaces/:workspaceID/todos/:id/comments` | New comment activity (`201`) |
| GET | `/workspaces/:workspaceID/todos/:id/activity` | Todo activity page |
| GET, POST | `/workspaces/:workspaceID/todo-views` | Visible views or a new saved view (`201`) |
| GET, PUT, DELETE | `/workspaces/:workspaceID/todo-views/:viewID` | View, replaced view, or `204` |
| GET | `/workspaces/:workspaceID/todo-views/:viewID/todos` | Matching todo page |
| GET, POST | `/workspaces/:workspaceID/todos` | List and create todos. Filter by label, project, milestone, assignee, completion, and due date. |
| GET, PUT, DELETE | `/workspaces/:workspaceID/todos/:id` | Read, update, or delete a todo |
| GET, POST | `/workspaces/:workspaceID/labels` | List and create workspace labels |
| PATCH, DELETE | `/workspaces/:workspaceID/labels/:labelID` | Rename or delete a label |
| PUT, DELETE | `/workspaces/:workspaceID/todos/:id/labels/:labelID` | Attach or remove a label idempotently |
| GET, POST | `/workspaces/:workspaceID/projects` | List and create workspace projects |
| GET, PUT, DELETE | `/workspaces/:workspaceID/projects/:projectID` | Read, update, or delete a project |
| GET, POST | `/workspaces/:workspaceID/projects/:projectID/milestones` | List and create project milestones |
| GET, PUT, DELETE | `/workspaces/:workspaceID/projects/:projectID/milestones/:milestoneID` | Read, update, or delete a milestone |
| GET, POST | `/workspaces/:workspaceID/journal-entries` | List and create journal entries (`title`, `body`) |
| GET, PUT, DELETE | `/workspaces/:workspaceID/journal-entries/:id` | Read, replace, delete an entry |
| GET, POST | `/workspaces/:workspaceID/reading-list/items` | List and create reading list items (`title`, `url`, `read`) |
| GET, PUT, DELETE | `/workspaces/:workspaceID/reading-list/items/:id` | Read, replace, delete an item |

Run migration `00007` before deployment. Owners and admins can invite existing
users for seven days. The in-app inbox records invitations, responses, todo
assignments and comments by other users on assigned todos. No email, push,
broker or worker is required. Completing a recurring todo generates at most
one successor, including labels and project assignments. Search with
`?search=launch&sort=due_at` and save filters privately or share them with
the workspace. See [collaboration and recurrence](docs/http-api.md#workspace-invitations).

Every application request other than the probes needs a bearer JWT whose subject is an existing
user. Except for their invitation decisions, non-members accessing workspace resources get a concealing `404`. The removed `legacy` runtime mode
(unauthenticated in-memory `/users`, `/journal-entries`, `/reading-list-items`)
is rejected at startup (`APP_RUNTIME_MODE=legacy`); `tenant` is the only mode
and the default. Users are global and have no HTTP endpoint: they are
provisioned out of band, or in Go through `bootstrap.NewApp(...).Users`, which
publishes a best-effort in-process `user.created.v1` event after commit and
persists the same user-created event in a transactional outbox; see
[ai-context/internal-eventbus-harness.md](ai-context/internal-eventbus-harness.md).

See [docs/README.md](docs/README.md), [docs/http-api.md](docs/http-api.md), and
[docs/architecture/architecture.md](docs/architecture/architecture.md) for full developer, API, and
architecture guides.

## Service return values and port naming

Application service methods and their inbound ports return `mo.Result[T]` from
`github.com/samber/mo` (`mo.Ok(value)` on success, `mo.Err[T](err)` on failure)
and use explicit resource-named methods (`CreateUser`, `CreateTodo`,
`CreateJournalEntry`, `CreateReadingListItem`, etc.). Domain validation and
outbound repository ports return standard Go errors; services use
`mo.TupleToResult` at the repository boundary.

Concrete layer types and constructors are feature-prefixed (`TodoHandler`,
`NewTodoService`, `NewJournalEntryRepository`, `WorkspaceApplicationService`).
The older generic names remain as deprecated aliases; use the canonical names in
new code (see `ai-context/module-harness.md`).

Call `.Get()` in delivery adapters or callers and match sentinel errors with
`errors.Is`:

```go
user, err := userService.GetUserByID(ctx, id).Get()
```

## In-process Go services (`bootstrap.NewApp`)

`bootstrap.NewApp(ctx, cfg, logger)` opens the configured PostgreSQL database,
verifies schema and RLS readiness, and returns the services below, or a startup
error. It owns one connection pool: call `app.Close()` when done. Only
`cfg.Database` is used. Resource services are workspace scoped: each call names
the acting user and the workspace, and the service authorizes the actor first.

| Field | Inbound port | Methods |
| --- | --- | --- |
| `app.Workspaces` | `tenantports.WorkspaceService` | `CreateWorkspace`, `ListWorkspaces`, `AddMember`, `Require`, ... |
| `app.Inbox` | `tenantports.InboxService` | Invite users, resolve invitations, list and read notifications |
| `app.Activity` | `todoports.ActivityService` | Comment and list todo activity |
| `app.Views` | `todoports.ViewService` | Save, retrieve, list, delete and execute views |
| `app.Users` | `coreports.UserService` | `CreateUser`, `GetUserByID`, `ListUsers` |
| `app.Todo` | `todoports.TenantTodoService` | Create, read, filter, update, and delete todos |
| `app.Labels` | `todoports.TenantLabelService` | Manage workspace labels and todo associations |
| `app.Projects` | `todoports.TenantProjectService` | Manage workspace projects and milestones |
| `app.Journal` | `journalports.TenantEntryService` | `Create`, `GetByID`, `List`, `Update`, `Delete` |
| `app.ReadingList` | `readingports.TenantItemService` | `Create`, `GetByID`, `List`, `Update`, `Delete` |

Lists use 1-based pages (default size 20, maximum 100) with the scoped
matching count. Inbox, activity and view lists show newest first. Todos
default to ascending ID and support explicit sorting.

```go
app, err := bootstrap.NewApp(ctx, cfg, logger)
if err != nil { /* startup error: configuration, connection, schema, RLS */ }
defer app.Close()
todo, err := app.Todo.Create(ctx, actor, workspaceID, todoports.TodoInput{Title: "Buy milk"}).Get()
```

Data is durable: records committed through one `App` are visible to the next.
Each use case runs in one PostgreSQL transaction owned by the service; see
[ai-context/store-transactor-harness.md](ai-context/store-transactor-harness.md).

## PostgreSQL, multi-tenancy, and local tools

- **Database & migrations:** `internal/platform/database` provides a GORM
  PostgreSQL connection pool, the single transaction standard `store.UnitOfWork`
  (`UnitOfWork`, `Work`), `helpers.BindTenant` (sets transaction-local
  `app.tenant_id` inside the service's transaction for PostgreSQL Row-Level
  Security), and two-step schema
  migrations (`auto` GORM `AutoMigrate` + Goose SQL in
  [internal/platform/database/migrations](internal/platform/database/migrations/README.md)).
- **Workspace multi-tenancy:** `internal/modules/tenant` implements workspace
  creation, membership lifecycle, RBAC (`owner`, `admin`, `member`), and
  ownership transfer. The Todo, Journal, and Reading List modules use
  tenant-scoped PostgreSQL repositories under RLS. The Todo module also owns
  labels, projects, and milestones. A todo can carry multiple labels and belong
  to one project with an optional milestone from that project.
- **Local Docker Compose stacks:** [cmd/tools](cmd/tools/README.md) provides
  localhost-bound Compose stacks for PostgreSQL 18, Grafana Loki + Alloy +
  Grafana, and Redpanda. The tools guide also covers the PostgreSQL 19
  integration profile, authenticated API smoke flow, and opt-in pgstream relay.

## Verification

```sh
go vet ./...
go build ./...
go test -count=1 ./...
go test -race -count=1 ./...
```

Run PostgreSQL and RLS integration tests against a running PostgreSQL 19 instance.
The local Compose stack uses PostgreSQL 18, so point the DSN at a separate PostgreSQL 19 instance
(for example `docker run --rm -e POSTGRES_USER=hexagonal -e POSTGRES_PASSWORD=<password> -e POSTGRES_DB=hexagonal_test -p 127.0.0.1:5432:5432 postgres:19`):

```sh
TEST_DATABASE_ADMIN_DSN="postgres://hexagonal:<password>@127.0.0.1:5432/hexagonal_test?sslmode=disable" \
  go test -tags=integration -count=1 ./tests/integration/...
```
