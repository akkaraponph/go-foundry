# Core ports

`internal/modules/core/ports` defines the inbound (primary) and outbound (secondary) interfaces for the `core` module:

- **Inbound ports (implemented by `services`, consumed by delivery adapters):** `UserService` (`CreateUser`, `GetUserByID`, `ListUsers`) and `TodoService` (`CreateTodo`, `GetTodoByID`, `ListTodos`, `UpdateTodo`, `DeleteTodo`), returning `mo.Result[T]`.
- **Outbound ports (consumed by `services`, implemented by persistence/event adapters):** `UserRepository`, `UserCreatedPublisher`, `TodoRepository`, and `UnitOfWork` (`WithinTx`).

