# golang-hexagonal-base

## Run the API

```sh
go run ./cmd/api
```

The server listens on `:3000` by default. Configuration loads from an optional
`config.yaml` in the working directory. Copy `config.example.yaml` to start one.
Set `APP_HTTP_ADDR` to override the file, or use the existing `HTTP_ADDR`
variable. If both are set, `APP_HTTP_ADDR` wins. For example:

```sh
APP_HTTP_ADDR=:8080 go run ./cmd/api
```

Set `APP_CONFIG_FILE` to require a YAML file at a specific path. Invalid
configuration stops the server during startup.

| Method | Path | Purpose |
| --- | --- | --- |
| GET | `/healthz` | Liveness check |
| POST | `/users` | Create a user from JSON `name` and `email` |
| GET | `/users/:id` | Fetch a user |
| GET | `/users?page=1&page_size=20` | List users (maximum page size 100) |

The user repository is in memory. Records are lost when the process stops.
Successful user creation emits a best-effort in-process `user.created.v1`
event observed by a structured log. See `ai-context/internal-eventbus-harness.md`
for its delivery and failure policy.

Run checks with `go vet ./...`, `go build ./...`, `go test -count=1 ./...`,
and `go test -race -count=1 ./...`.

## Service return values

Application service methods and their inbound interfaces return `mo.Result[T]`
from `github.com/samber/mo`. Use `mo.Ok(value)` for success and `mo.Err[T](err)`
for failure. Domain validation and repository methods use Go errors. Use
`mo.TupleToResult` to convert a repository's `(T, error)` at the service boundary.

Call `.Get()` to handle the value and error in a delivery adapter or another
caller. Use `errors.Is` to check for a known error.

```go
user, err := userService.GetByID(ctx, id).Get()
```

## Todo, Journal, and Reading List

Call `bootstrap.NewApp()` from Go code in this repository to initialize the
three services with in-memory storage. Each service supports creating, fetching,
listing, updating, and deleting records. Updates replace the editable fields and
preserve the ID and creation time.

| Service | Editable fields |
| --- | --- |
| `app.Todo` | Title, optional description, and completion status |
| `app.Journal` | Title and body |
| `app.ReadingList` | Title, an absolute HTTP or HTTPS URL without credentials, and read status |

`List(ctx, page, pageSize)` returns records in ascending ID order. Pages start at
1, with a default size of 20 and a maximum size of 100.

```go
app := bootstrap.NewApp()
todo, err := app.Todo.Create(ctx, ports.TodoInput{Title: "Buy milk"}).Get()
```

The example uses `internal/adapters/bootstrap` and `internal/core/ports`.
The services are available through Go ports. Records live for the lifetime of
the app instance.

Each feature owns its in-memory repository. `internal/adapters/repositories/store`
provides only transaction coordination. Repositories sharing a `store.Store`
can participate in `WithinTx` by using its supplied context. The store rolls
back recorded writes on error, cancellation, or panic and hides uncommitted
writes from other callers. It has no restart durability; a database is required
for durable ACID transactions. See `ai-context/store-transactor-harness.md`.
