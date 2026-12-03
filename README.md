# golang-hexagonal-base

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

| Method | Path | Purpose |
| --- | --- | --- |
| GET | `/healthz` | Liveness check |
| POST | `/users` | Create a user from JSON `name` and `email` |
| GET | `/users/:id` | Fetch a user by ID |
| GET | `/users?page=1&page_size=20` | List users (max page size 100) |
| POST | `/journal-entries` | Create a journal entry (`title`, `body`) |
| GET | `/journal-entries` | List journal entries |
| GET | `/journal-entries/:id` | Fetch a journal entry by ID |
| PUT | `/journal-entries/:id` | Replace a journal entry's editable fields |
| DELETE | `/journal-entries/:id` | Delete a journal entry |
| POST | `/reading-list-items` | Create a reading list item (`title`, `url`, `read`) |
| GET | `/reading-list-items` | List reading list items |
| GET | `/reading-list-items/:id` | Fetch a reading list item by ID |
| PUT | `/reading-list-items/:id` | Replace a reading list item's editable fields |
| DELETE | `/reading-list-items/:id` | Delete a reading list item |

The HTTP API runs in `legacy` mode by default (`APP_RUNTIME_MODE=legacy`), wiring
in-memory repositories (`UserRepository` on its own store; `Journal` and
`ReadingList` on a shared `store.Store`). Records live for the lifetime of the
process. Successful user creation emits a best-effort in-process
`user.created.v1` event observed by a structured log; see
[ai-context/internal-eventbus-harness.md](ai-context/internal-eventbus-harness.md).

Setting `APP_RUNTIME_MODE=tenant` (with `database` and `jwt` configuration)
starts `bootstrap.NewTenantAPI`, verifying PostgreSQL schema/RLS readiness,
serving `/healthz` and `/readyz`, and mounting bearer-JWT-authenticated
`/workspaces` endpoints while omitting unscoped legacy routes.

See [docs/README.md](docs/README.md), [docs/http-api.md](docs/http-api.md), and
[docs/architecture.md](docs/architecture.md) for full developer, API, and
architecture guides.

## Service return values and port naming

Application service methods and their inbound ports return `mo.Result[T]` from
`github.com/samber/mo` (`mo.Ok(value)` on success, `mo.Err[T](err)` on failure)
and use explicit resource-named methods (`CreateUser`, `CreateTodo`,
`CreateJournalEntry`, `CreateReadingListItem`, etc.). Domain validation and
outbound repository ports return standard Go errors; services use
`mo.TupleToResult` at the repository boundary.

Call `.Get()` in delivery adapters or callers and match sentinel errors with
`errors.Is`:

```go
user, err := userService.GetUserByID(ctx, id).Get()
```

## In-process Go services (`bootstrap.NewApp`)

Call `bootstrap.NewApp()` from Go code to construct `Todo`, `Journal`, and
`ReadingList` services backed by a shared in-memory `store.Store` transactor:

| Field | Inbound port | Methods |
| --- | --- | --- |
| `app.Todo` | `ports.TodoService` | `CreateTodo`, `GetTodoByID`, `ListTodos`, `UpdateTodo`, `DeleteTodo` |
| `app.Journal` | `journalports.EntryService` | `CreateJournalEntry`, `GetJournalEntryByID`, `ListJournalEntries`, `UpdateJournalEntry`, `DeleteJournalEntry` |
| `app.ReadingList` | `readingports.ItemService` | `CreateReadingListItem`, `GetReadingListItemByID`, `ListReadingListItems`, `UpdateReadingListItem`, `DeleteReadingListItem` |

List methods return records in ascending ID order (1-based `page`, default
`page_size` 20, max 100):

```go
app := bootstrap.NewApp()
todo, err := app.Todo.CreateTodo(ctx, ports.TodoInput{Title: "Buy milk"}).Get()
```

Repositories sharing one `store.Store` can join `app.UnitOfWork.WithinTx` when
called with the callback's context. The store rolls back recorded writes on
error, cancellation, or panic; see
[ai-context/store-transactor-harness.md](ai-context/store-transactor-harness.md).

## PostgreSQL, multi-tenancy, and local tools

- **Database & migrations:** `internal/platform/database` provides a GORM
  PostgreSQL connection pool, control-plane `store.UnitOfWork` (`WithinTx`, `Work`),
  tenant-scoped `store.TenantUnitOfWork` (`WithinTenant`, `ScopedTx`, setting transaction-local
  `app.tenant_id` for PostgreSQL Row-Level Security), and two-step schema
  migrations (`auto` GORM `AutoMigrate` + Goose SQL in
  [internal/platform/database/migrations](internal/platform/database/migrations/README.md)).
- **Workspace multi-tenancy:** `internal/modules/tenant` implements workspace
  creation, membership lifecycle, RBAC (`owner`, `admin`, `member`), and
  ownership transfer; `internal/modules/reading_list/adapters/postgres`
  implements tenant-scoped item persistence under RLS.
- **Local Docker Compose stacks:** [cmd/tools](cmd/tools/README.md) provides
  localhost-bound Compose stacks for PostgreSQL 18, Grafana Loki + Alloy +
  Grafana, and Redpanda.

## Verification

```sh
go vet ./...
go build ./...
go test -count=1 ./...
go test -race -count=1 ./...
```

Run PostgreSQL and RLS integration tests against a running PostgreSQL instance:

```sh
TEST_DATABASE_ADMIN_DSN="postgres://hexagonal:<password>@127.0.0.1:5432/hexagonal?sslmode=disable" \
  go test -tags=integration -count=1 ./tests/integration/...
```
