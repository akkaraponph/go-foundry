# Agent instructions

## Project state

This repository is a Go backend scaffold. It has a runnable Fiber
v3 API in `cmd/api`, an in-memory user module, and other in-progress feature
packages. Inspect the working tree before implementing a task. Do not treat the
layout below as code that already exists.

The intended modular monolith layout is:

```text
cmd/api/                  HTTP server entry point
internal/bootstrap/       dependency construction and lifecycle
internal/shared/configs/  configuration loading and validation
internal/platform/        shared database, logging, and HTTP infrastructure
internal/modules/<name>/domain/       business rules and types
internal/modules/<name>/application/  use cases and ports
internal/modules/<name>/adapter/http/ HTTP handlers and DTOs
internal/modules/<name>/adapter/postgres/ persistence adapter
migrations/               database migrations
tests/architecture/       boundary checks
tests/integration/        integration tests
```

Create only the directories and files needed for the current task. Keep the
domain and application layers independent of Fiber, GORM, and HTTP concerns.
Keep handlers thin, define interfaces where they are consumed, and wire
dependencies explicitly in bootstrap code.

## Project guidance

Task-specific guidance lives in `ai-context/`. Read only the files that match
the task before editing:

| Task | Read |
| --- | --- |
| HTTP handlers, routes, middleware, DTOs, Fiber behavior | `ai-context/fiberv3-harness.md` |
| PostgreSQL, GORM, queries, migrations, DB performance | `ai-context/gorm-harness.md` |
| In-memory repositories, `WithinTx`, the shared `store` transactor | `ai-context/store-transactor-harness.md` |
| The current `user.created.v1` event, its publisher port and observer | `ai-context/internal-eventbus-harness.md` |
| The `pkg/eventbus` in-process bus and its subscribers | `ai-context/inmemory-eventbus-harness.md` |
| Event design in general: delivery guarantees, outbox, broker choice | `ai-context/eda-harness.md` |
| Durable background jobs with River Queue (OSS only, no River Pro) | `ai-context/riverqueue-harness.md` |
| Goroutines, concurrency, and `context.Context` flow across layers | `ai-context/goroutine-context-harness.md` |

- If Fiber is used, use Fiber v3 APIs and verify them against the version
  selected in `go.mod`.
- These harnesses are engineering guidance, not proof that a dependency or
  package exists. Check `go.mod` and the actual source before applying
  examples or commands; do not add GORM, PostgreSQL, or River just because a
  harness describes them. When a harness disagrees with the source, report
  the discrepancy instead of silently changing either.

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
4. Validate untrusted input at the transport boundary. Keep domain errors
   independent of HTTP status codes, and map them to safe client responses in
   the HTTP adapter. Do not log secrets or expose internal errors to clients.
5. Add focused tests for changed behavior and important failure paths. Use
   integration tests when a database or external dependency is essential to
   verify the behavior. Do not weaken tests to accommodate an incorrect change.
6. Avoid new dependencies, infrastructure, abstractions, and unrelated
   refactors unless the task requires them.

## In-memory store and transactions

The in-memory repositories share state across requests, so these rules prevent
data races and lost updates. Details are in
`ai-context/store-transactor-harness.md`.

1. Application code and services use only `ports.Transactor.WithinTx`.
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
5. Only repositories built on the same `store.Store` join one transaction.
   The HTTP user repository currently has its own store.
6. Store and return values, not pointers or shared slices and maps, so callers
   cannot mutate repository state outside the lock.
7. These locks cover one process and are not durable. Multiple instances or a
   database need database transactions and constraints instead.
8. Run `go test -race` for any change to a repository or the store, and add a
   concurrent test when changing locking or check-then-write logic.

## Verification and reporting

For Go changes, run `gofmt` on changed Go files, then run the applicable checks:

```sh
go vet ./...
go build ./...
go test -count=1 ./...
go test -race -count=1 ./...
```

Run configured linters and relevant integration or architecture tests when
available. Report checks that cannot meaningfully run instead of claiming they
passed. Report the files changed,
the checks actually run and their results, and any remaining limitations.
