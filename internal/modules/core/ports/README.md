# Core ports

`internal/modules/core/ports` defines the interfaces and contracts for the `core` module:

- **Inbound port (implemented by `services`, consumed by in-process callers):** `UserService` (`CreateUser`, `GetUserByID`, `ListUsers`), returning `mo.Result[T]`.
- **Outbound ports (consumed by `services`, implemented by persistence/event adapters):** `UserRepository` (PostgreSQL, `adapters/postgres`) and `UserCreatedPublisher`.
- **Shared contracts:** `TodoInput` and `ErrTodoNotFound`, reused by the workspace-scoped `todo` module.

Transactions are not a port: services hold the concrete `*store.UnitOfWork` and open them with `UnitOfWork(ctx, fn)` (see `ai-context/store-transactor-harness.md`).
