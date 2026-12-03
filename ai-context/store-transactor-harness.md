# PostgreSQL unit of work

## Scope

`internal/platform/database/store` owns transaction coordination only:
`*store.UnitOfWork` (`UnitOfWork`, `DB`) and `store.Work`. Feature repositories
own their queries, uniqueness rules, and errors. Do not add a generic CRUD
repository to `store`. A new feature implements the operations its application
port needs.

There is no in-memory store. The earlier `store.Store`, `Store.Read/Write`, and
`Tx.Undo` were removed, along with the in-memory repositories and the unscoped
"legacy" runtime that used them. `*store.UnitOfWork` is the single production
transaction standard.

## Transaction boundary

A service holds the concrete `*store.UnitOfWork` and runs each use case that
needs atomicity as:

```go
err := s.uow.UnitOfWork(ctx, func(txCtx context.Context) error {
	// every repository call in this use case takes txCtx
	return s.repo.Create(txCtx, record)
})
```

Assign result variables only inside the callback's success path and return them
after `UnitOfWork` returns nil, so a rolled-back use case yields no value.
Services never call GORM or `store.Work`.

`UnitOfWork` guarantees:

- commit when the callback returns nil, and the commit error is returned;
- rollback on a callback error, a panic (re-raised), or a context canceled
  before commit, even when the callback itself returned nil;
- nested transactions are rejected (`ErrNestedTransaction`), including through
  another unit of work;
- a nil unit of work, nil callback, or already canceled context is refused.

A repository holds only the unit of work and resolves its handle with
`store.Work(ctx, r.uow.DB())`. `Work` returns the open transaction's handle and
`inTx == true`; outside a transaction it returns a plain connection and
`inTx == false`. It rejects a context whose transaction ended
(`ErrTransactionClosed`) and a handle belonging to another pool
(`ErrWrongDatabase`). Writes and tenant-scoped operations must check `inTx` and
fail closed (`ErrMissingControlTx`, `serviceopt.ErrMissingTenantScope`).

Keep callbacks short. Do not start goroutines, do external I/O, publish events,
or call a repository with the parent `ctx` inside the callback.

## Tenant scoping

For workspace data, authorize first, then open the unit of work and bind the
tenant as its first step:

```go
access, err := s.auth.Require(ctx, actor, tenantID, tenant.PermissionResourcesWrite)
...
err = s.uow.UnitOfWork(ctx, func(txCtx context.Context) error {
	txCtx, err := serviceopt.BindTenant(txCtx, s.uow, access)
	if err != nil {
		return err
	}
	return s.repo.CreateTodo(txCtx, access.TenantID, todo)
})
```

`serviceopt.BindTenant` sets transaction-local `app.tenant_id` with
`set_config(..., true)` inside the service's transaction; it never opens one.
It fails closed for blank access, no transaction, a closed or foreign
transaction, and a transaction already bound to another tenant. Tenant
repositories call `serviceopt.RequireTenant(ctx, r.uow.DB(), tenantID)` after
`Work` reported `inTx`, and keep a `tenant_id` predicate in every query, so
isolation holds through both the application and PostgreSQL RLS.

## Guarantees and limits

- **Atomicity and isolation:** PostgreSQL transactions at the server's default
  isolation level (READ COMMITTED). A read followed by a write is not atomic by
  itself.
- **Read-modify-write:** use a conditional `UPDATE ... WHERE tenant_id = ? AND
  id = ?` with a `RowsAffected` check, `SELECT ... FOR UPDATE`, or a unique
  constraint, and test with concurrent sessions. A process-local mutex does not
  protect multiple instances.
- **Durability:** committed data survives restarts.

A transaction does not make external events or network effects transactional.
Publish a best-effort event only after the outermost successful commit, and do
not fail a committed write because publication failed. For required delivery,
use a durable outbox written in the same transaction.

See `docs/architecture.md` (PostgreSQL transactions) and `tests/integration`
(`unit_of_work_test.go`, `tenant_scope_test.go`) for verified behavior.
