# Goroutines and context propagation

## Scope

How `context.Context` flows through every layer, and when and how a goroutine
may be started. Applies to handlers, services, repositories, the event bus,
bootstrap, and `cmd/api`. For Fiber request-context rules see
`fiberv3-harness.md`; for transactions see `store-transactor-harness.md`; for injectable
clock/ID/logger see `service-options-harness.md`.

## Current state (verified against source)

- Go 1.27 (`go.mod`); Fiber v3, where `c.Context()` returns the request's
  `context.Context`.
- User handlers derive `context.WithTimeout(c.Context(), 5*time.Second)`, defer
  `cancel`, and pass that context to the service.
- Services take `ctx` as the first parameter, check `ctx.Err()` first, and pass
  `ctx` to repositories and the event publisher.
- Repositories pass `ctx` to `store.Read`/`store.Write`, which check
  cancellation and detect a running transaction from the context.
- The event bus dispatches synchronously with the caller's context.
- The only production goroutine is the signal-driven shutdown goroutine in
  `cmd/api/main.go`, which uses a bounded `context.WithTimeout`.
- `golang.org/x/sync` (errgroup, singleflight) is not a dependency.

## The context chain

```text
Fiber handler      ctx, cancel := context.WithTimeout(c.Context(), timeout); defer cancel()
  -> service       func (s *Service) Op(ctx context.Context, ...)  // check ctx.Err() first
    -> unit of work  WithinTx/WithinTenant(ctx, func(txCtx context.Context) error { ... })  // use txCtx inside
      -> repository  func (r *Repo) Op(ctx context.Context, ...)  // store.Read/Write, store.Work, store.ScopedTx
    -> publisher   PublishX(ctx, ...)  // after the write or commit succeeds
```

Rules:

1. Every function that does I/O, waits, takes a lock, or calls another layer
   takes `ctx context.Context` as its first parameter. Ports (interfaces) in
   `ports`/`application` declare it, so every adapter receives it.
2. Pass the context you were given. Do not create `context.Background()` or
   `context.TODO()` below `main`, bootstrap, or tests. Do not store a context in
   a struct field.
3. The handler sets the request's deadline. A service or repository may
   shorten it with `context.WithTimeout`, never extend it, and always
   `defer cancel()`.
4. Check `ctx.Err()` at the start of each use case and before expensive or
   blocking steps. Return the context error unchanged (wrap with `%w` if
   needed) so callers can match `context.Canceled` and
   `context.DeadlineExceeded`.
5. Inside `WithinTx` or `WithinTenant`, pass the callback's `txCtx` to every
   call. Using the outer `ctx` runs outside the transaction: it deadlocks on the
   in-memory store lock, and on PostgreSQL `store.ScopedTx` fails with
   `ErrMissingTenantScope` while `store.Work` silently uses a separate
   connection outside the transaction.
6. Pass owned data, not `fiber.Ctx`. Copy request strings (`strings.Clone`) or
   bind into structs before they leave the handler; never use `fiber.Ctx`
   after the handler returns.
7. Use context values only for request-scoped metadata (transaction, request
   ID, trace). Use an unexported key type. Never pass dependencies or optional
   parameters through context.
8. Log with the context-aware `slog` methods (`ErrorContext`, `InfoContext`).

## Goroutines

The default is no goroutine. Request handling, services, repositories, and
event handlers run synchronously on the caller's goroutine. Add concurrency
only when a measured need exists, and follow these rules:

1. **Every goroutine has an owner and an exit.** The code that starts it must
   be able to stop it (context cancellation or a closed channel) and wait for
   it (`sync.WaitGroup`, preferably `wg.Go`). No untracked fire-and-forget
   goroutines.
2. **Pass the context in.** A goroutine started for a request receives the
   request context (or a child of it) and returns when it is done. Never
   capture `fiber.Ctx` in a goroutine.
3. **Bound the concurrency.** Use a fixed worker count or a semaphore (a
   buffered channel); never one goroutine per item from untrusted input.
4. **Collect errors and panics.** Return errors to the owner. A goroutine that
   can panic must recover and report it, because a panic outside the request
   goroutine is not caught by Fiber's `recover` middleware and kills the
   process.
5. **No goroutines inside `WithinTx` or `WithinTenant`.** The transaction context is bound to
   the callback's goroutine and lifetime.
6. **Shared state is synchronized.** Maps, slices, and counters touched by
   more than one goroutine are protected by the store, a mutex, an atomic, or
   are owned by one goroutine and accessed through channels.
7. **Work that outlives the request** (post-commit side effects, background
   jobs) must not keep using the request context, which is canceled when the
   response is sent. Use `context.WithoutCancel(ctx)` plus a
   `context.WithTimeout` bound, keep it tracked by an owner that shutdown waits
   for, and document the choice. For work that must not be lost, use a durable
   queue (see `riverqueue-harness.md`), not a goroutine.
8. **Shutdown waits.** Long-lived goroutines (workers, consumers) are started
   and stopped from bootstrap and are stopped before `main` returns, within
   the shutdown timeout.
9. **Dependencies.** Do not add `golang.org/x/sync` (errgroup) without a task
   that needs it; `sync.WaitGroup` with a result channel or error slice is
   enough for most cases.

Example of bounded, cancellable fan-out in a service:

```go
func (s *Service) loadAll(ctx context.Context, ids []string) ([]Item, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	items := make([]Item, len(ids))
	errs := make([]error, len(ids))
	sem := make(chan struct{}, 4) // bound concurrency
	var wg sync.WaitGroup
	for i, id := range ids {
		wg.Go(func() {
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-ctx.Done():
				errs[i] = ctx.Err()
				return
			}
			items[i], errs[i] = s.repo.GetByID(ctx, id)
			if errs[i] != nil {
				cancel() // stop the others early
			}
		})
	}
	wg.Wait()
	if err := errors.Join(errs...); err != nil {
		return nil, err
	}
	return items, nil
}
```

## Tests

- Add tests for a canceled context and an expired deadline on each new use
  case: no repository write happens, and the context error is returned.
- Use `t.Context()` in tests instead of `context.Background()`.
- Run `go test -race -count=1 ./...` for any change that adds a goroutine,
  a lock, or shared state. Add a test that runs the operation concurrently.
- A test that starts goroutines must wait for them before it returns.

## Review checklist

- [ ] Every new function across a layer boundary takes `ctx` first.
- [ ] No `context.Background()`/`TODO()` outside `main`, bootstrap, or tests.
- [ ] Every derived context has `defer cancel()`.
- [ ] `txCtx`, not the outer `ctx`, is used inside `WithinTx`/`WithinTenant`.
- [ ] No `fiber.Ctx` or borrowed request data escapes the handler.
- [ ] Every goroutine is bounded, cancellable, awaited, and recovers panics.
- [ ] Race tests pass.
