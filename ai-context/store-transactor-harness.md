# In-memory store and unit of work

## Scope

`internal/platform/database/store` owns transaction coordination only. Todo,
Journal, Reading List, and User repositories own their records, indexes,
uniqueness rules, and errors. Do not add a generic CRUD repository to `store`.
A new feature should implement the operations its application port needs.

## Transaction boundary

Create a single `store.Store` for feature repositories that must participate in
one transaction. The application operation calls `WithinTx(ctx, callback)` and
passes the callback's context to every participating repository call. Each
repository uses `Store.Read` for reads and `Store.Write` for mutations, registering
an inverse operation with `Tx.Undo` immediately after each mutation. Returning
an error rolls back all registered mutations in reverse order. Cancellation
before commit and panics also roll back. A successful callback commits when
`WithinTx` returns nil. Standalone `Write` calls run as one-operation transactions.

The store holds one write lock for the full transaction, so other readers and
writers cannot see uncommitted records. Keep callbacks short. Do not perform
external I/O, spawn concurrent work, or call a repository with the parent
context inside a transaction. Nested transactions are rejected. A transaction
context cannot be used after completion or with a different store.

## Unit of work across layers

Services own the transaction boundary through the port `ports.UnitOfWork`
(`WithinTx`) and pass the callback's `txCtx` to every repository call of the use
case. Services never import `internal/platform/database/store`. The in-memory
`*store.Store` implements `ports.UnitOfWork` for the Todo, Journal, and Reading
List repositories, which hold that store and use `Read`/`Write`. The PostgreSQL
equivalents are `*store.UnitOfWork` (control plane, repositories call
`store.Work(ctx, r.uow.DB())`) and `*store.TenantUnitOfWork` (tenant scoped,
`WithinTenant` plus `store.ScopedTx(ctx, r.uow.DB(), tenantID)`); see
`docs/architecture.md` (service and repository layering).

## Guarantees and limits

- **Atomicity:** Registered in-memory mutations commit or roll back together.
- **Consistency:** Feature repositories enforce their own invariants while the
  store serializes writes; callers must register undo for every mutation.
- **Isolation:** One store-wide lock serializes transactions and blocks readers
  during uncommitted writes.
- **Durability:** None across process restart or crash. Records and undo logs
  exist only in memory. Use a durable database transaction when persistence is
  required.

This mechanism does not make external events or network effects transactional.
Publish a best-effort event only after the outermost successful commit. For
required delivery, use a durable outbox with the eventual database write.
