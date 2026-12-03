# Core ports

`internal/modules/core/ports` defines the interfaces and contracts for the `core` module:

- **Inbound port (implemented by `services`, consumed by in-process callers):** `UserService` (`CreateUser`, `GetUserByID`, `ListUsers`), returning `mo.Result[T]`.
- **Outbound ports (consumed by `services`, implemented by persistence/event adapters):** `UserRepository` (PostgreSQL, `adapters/postgres`) and `UserCreatedPublisher`.
- **Shared contracts:** `TodoInput` and `ErrTodoNotFound`, plus workspace IDs, resource permissions, `Access`, and `WorkspaceAuthorizer` used by the resource modules.

The tenant service implements `WorkspaceAuthorizer` without importing Todo,
Journal, or Reading List. Each resource module accepts that small interface in
its constructor and keeps its repository port and PostgreSQL adapter inside the
module. `internal/adapters/bootstrap/runtime.go` creates the tenant service and
passes it to those constructors. The import direction is resource module →
`core/ports` ← tenant module; bootstrap imports both sides to connect them.

Transactions are not a port: services hold the concrete `*store.UnitOfWork` and open them with `UnitOfWork(ctx, fn)` (see `ai-context/store-transactor-harness.md`).
