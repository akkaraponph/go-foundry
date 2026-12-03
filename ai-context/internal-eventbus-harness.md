# Internal event bus harness

## Purpose

The API publishes one completed business fact, `user.created.v1`, after the
user repository has stored a new user. An in-process observer records a
structured log with the event ID and user ID. This is a best-effort reaction;
it does not change user state.

## Boundaries and wiring

- `internal/modules/core/ports.UserCreatedPublisher` is the narrow outbound port used
  by the user service. The service retains its `mo.Result[domain.User]` return
  contract.
- `internal/modules/core/domain/events.UserCreated` owns the event name and
  minimal payload. It carries only `UserID`, never email or other personal data.
- `internal/adapters/events.Publisher` translates that fact to an
  `internal/platform/eventbus.Event` and publishes it. `LogUserCreated` is the
  first observer.
- `internal/adapters/bootstrap` (`newRuntime`, shared by `NewTenantAPI` and
  `NewApp`) creates one bus, registers the observer once before serving
  requests, injects the publisher, and closes the bus, then the connection
  pool, from Fiber's post-shutdown hook (or `App.Close`).

`UserService.CreateUser` inserts the user inside its own
`UnitOfWork` callback and publishes only after that transaction has committed,
outside the callback, with a context detached from request cancellation and
bounded to 5 seconds. A validation failure, duplicate email, or rollback never
publishes. This is verified by `tests/integration/user_service_test.go`, which
checks from a separate connection that the row is committed when the publisher
runs.

## Delivery and error policy

The bus takes a snapshot of matching handlers, then wildcard handlers, and
invokes them synchronously in registration order. A handler error or panic is
logged without stopping later handlers. `PublishStrict` also returns joined
handler failures. A canceled context before dispatch, an invalid event, or a
closed bus prevents dispatch and returns an error. Cancellation during a
handler does not stop the remaining snapshot.

If publication fails after the user commit, the service logs the failure and
still returns the created user. Returning a failed create could encourage a
retry that conflicts with the user already stored. The log observer is
best effort; neither its failure nor a process crash is retried. There is no
persistence, replay, cross-process delivery, or outbox. Use a durable outbox or
job system before adding a reaction that must eventually happen.

`Close` rejects new publishes and subscriptions. It does not wait for a
dispatch already underway. Fiber's graceful shutdown drains requests before
the post-shutdown hook closes the bus. Do not close it before request draining.

## Verification

Run from the module root:

```sh
go test -count=1 ./internal/platform/eventbus ./internal/adapters/events ./internal/modules/core/services ./internal/adapters/bootstrap
go test -race -count=1 ./...
go vet ./...
go build ./...
```

Review these behaviors when changing the bus or publisher:

1. A successful user write publishes exactly one `user.created.v1` event with
   the expected user ID; validation and repository failures publish none.
2. Publication failure after a successful write is logged while the caller
   receives the created user.
3. Matching and wildcard handlers run in order; unrelated handlers do not run.
   Handler failures and panics do not prevent later handlers.
4. Cancellation before publish prevents dispatch. Unsubscribe and close affect
   future publishes; an already captured dispatch may still complete.
5. Race tests cover concurrent subscriptions, publishes, and removals. The
   in-process bus is not a substitute for a durable queue.
