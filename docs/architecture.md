# Architecture and Go services

The project uses ports to connect application services to their delivery and persistence adapters. Services call repository interfaces, and bootstrap functions construct the implementations. Domain values and application ports are independent of Fiber.

## Runtime entry points

| Entry point | What it wires |
| --- | --- |
| [`internal/bootstrap.NewAPI`](../internal/bootstrap/api.go) | Fiber, the health route, user handlers, the user service and its repository, and a user-created log observer |
| [`internal/adapters/bootstrap.NewApp`](../internal/adapters/bootstrap/app.go) | Todo, Journal, and Reading List Go services with separate repositories on a shared in-memory transactor |

The HTTP process starts at [`cmd/api`](../cmd/api/main.go). User requests go through [Fiber routes and handlers](../internal/adapters/http), then through the [user service](../internal/core/services/user_service.go) to the [user repository](../internal/adapters/repositories/user_repository.go). The handlers bind and validate HTTP input, pass a context with a five-second use-case timeout, and return application errors unchanged. The Fiber error handler maps each [application error](../internal/shared/errors/errors.go) kind to an HTTP status and client-safe message. Fiber has 10-second read and write timeouts and a 30-second idle timeout. See the [HTTP bootstrap](../internal/bootstrap/api.go).

User and Todo domain types, ports, and services live in [`internal/core`](../internal/core). The [user module](../internal/modules/user) provides aliases and HTTP and memory wrappers around the existing core and adapter packages. It also owns the user-created event definition and publisher adapter. [Journal](../internal/modules/journal) and [Reading List](../internal/modules/readinglist) each use `domain`, `ports`, and `services` packages. The [repositories](../internal/adapters/repositories) own the data for each feature.

## Go service contracts

`NewApp()` exposes these services to Go code inside this module. Each service supports `Create`, `GetByID`, `List`, `Update`, and `Delete`.

| Service | Input type | Editable fields and validation |
| --- | --- | --- |
| `app.Todo` | [`ports.TodoInput`](../internal/core/ports/todo.go) | `Title` is required. `Description` is optional. `Completed` records completion. |
| `app.Journal` | [`ports.EntryInput`](../internal/modules/journal/ports/ports.go) | `Title` and `Body` are required. |
| `app.ReadingList` | [`ports.ItemInput`](../internal/modules/readinglist/ports/ports.go) | `Title` is required. `URL` must be an absolute HTTP or HTTPS URL with a hostname and without credentials. `Read` records reading status. |

The domain trims surrounding whitespace from text fields. Updates replace the editable fields and preserve ID and creation time. `List(ctx, page, pageSize)` returns records in ascending ID order. Go services normalize pages below 1 to page 1, use 20 when page size is below 1, and cap larger page sizes at 100.

Application methods return `mo.Result[T]`. Call `.Get()` to obtain the value and error. Use `errors.Is` to match a sentinel error such as `ports.ErrTodoNotFound`. Declare new client-facing sentinels with the [shared errors package](../internal/shared/errors/errors.go), for example `apperrors.NotFound("user.not_found", "user not found")`, and attach a cause with `Wrap`; the copy still matches its sentinel. Repository ports use Go errors and services can convert a repository's `(T, error)` with `mo.TupleToResult`.

## In-memory transactions

Use `app.Transactor.WithinTx` when changes to Todo, Journal, and Reading List must commit together. `app.Transactor` is the [`ports.Transactor`](../internal/core/ports/transactor.go) port, so services and callers depend on the interface, not on the store package; a database-backed transactor can replace the store later. Pass the transaction callback's context to each service call and return any error to trigger rollback.


The [store](../internal/adapters/repositories/store/transactor.go) holds an exclusive lock for the callback. Other callers wait until it commits or rolls back. Repositories register undo operations for their writes, and the store runs them in reverse order on an error, cancellation observed before commit, or panic. A standalone write uses a single-operation transaction. Keep the callback short and synchronous, and keep external I/O outside it. The context is valid only during the callback and only for repositories tied to that store. Nested transactions are rejected. The HTTP user repository has its own store in the current wiring. All records are lost when the process exits. See the [store transactor guidance](../ai-context/store-transactor-harness.md).

## User-created event

On a successful repository write, the HTTP user service calls its `UserCreatedPublisher` port. The [event adapter](../internal/modules/user/adapter/events/publisher.go) publishes `user.created.v1` with the user ID as the sole payload field. The registered observer logs `user created` with `event_id` and `user_id`.

The [event bus](../internal/platform/eventbus/bus.go) invokes subscribers synchronously, matching the event type first and then wildcard subscribers. It logs subscriber failures and continues dispatch. If publication itself fails after the write, the service logs the failure and still returns the created user. Delivery is best effort and limited to the current process. The HTTP bootstrap closes the bus in Fiber's post-shutdown hook. See the [internal event bus guidance](../ai-context/internal-eventbus-harness.md).
