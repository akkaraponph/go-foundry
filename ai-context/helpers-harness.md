# Shared helpers

## Scope

`internal/shared/helpers` contains small application-wide helpers. Use it for
clock, ID, and logger defaults, plus PostgreSQL tenant-scope binding and
validation. Keep domain rules and module-specific behavior in their owning
modules.

## Clock, IDs, and logger

```go
record, err := domain.NewRecord(
	helpers.WithIDGenerator(), input.Name, helpers.WithClock(),
)
```

- Call the helpers directly when creating records. They do not hold mutable
  package state.
- Services that log accept the configured `*slog.Logger` explicitly in their
  constructors and use `helpers.WithLogger()` when none is supplied.
- Do not pass dependencies through `context.Context` (see
  `goroutine-context-harness.md`).

## Tenant scope helpers

Use `BindTenant` inside the service-owned unit-of-work callback before calling
tenant-scoped repositories. Repositories use `RequireTenant` to fail closed
when the transaction context is missing or scoped to a different tenant. See
`store-transactor-harness.md` for the transaction flow.

## Testing

Assert that IDs are non-empty and unique, timestamps fall within the create
window, and persisted rows retain those values. PostgreSQL `timestamptz` stores
microsecond precision, so allow up to one microsecond when comparing a returned
record with a record read back from the database.

## Current adoption

Used by every service: tenant `Service`, reading_list, todo, and journal
`TenantService`, and the core `UserService`. Tenant scoping helpers
(`BindTenant`, `RequireTenant`) live in the same package; see
`store-transactor-harness.md`.
