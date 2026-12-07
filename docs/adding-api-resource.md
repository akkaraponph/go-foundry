# Add a workspace-scoped API resource

This guide shows where a new resource belongs in this repository. It follows
the existing Todo, Journal, and Reading List examples; it is a checklist, not
copy-ready code. Read the linked implementation before copying a pattern.

## 1. Define the contract first

Write down the resource fields, validation rules, routes, response DTO, error
cases, authorization requirements, and list ordering/pagination. Keep the
workspace ID in the route and authenticated actor in middleware context. Do
not accept either identity from the JSON body. Decide whether the resource is
workspace scoped before writing persistence code.

The current HTTP conventions are in [HTTP API](http-api.md); layer boundaries
and transaction rules are in [module harness](../ai-context/module-harness.md),
[Fiber v3 harness](../ai-context/fiberv3-harness.md), and
[store transaction harness](../ai-context/store-transactor-harness.md).

## 2. Add the domain and ports

Create `internal/modules/<resource>/domain` for the resource value and its
deterministic invariants. Keep it independent of Fiber, GORM, HTTP status codes,
and database models. Add resource-specific input/page types and separate
inbound service and outbound repository contracts under `ports`. Name
repository operations explicitly, such as `CreateReadingListItem`, instead of
generic `Create` methods. Name concrete types and constructors with the
resource prefix, such as `ReadingListHandler`, `NewReadingListService` and
`NewReadingListRepository`, not `Handler` or `NewRepository`, which survive only
as deprecated aliases.

Use the existing [Todo module](../internal/modules/todo) as a tenant-scoped
reference and [Journal](../internal/modules/journal) or
[Reading List](../internal/modules/reading_list) to compare DTO and repository
patterns. Do not put one feature's concepts in `core` just to share a folder.

## 3. Implement the use case and PostgreSQL adapter

In `services`, check cancellation, authorize the actor for the requested
workspace and permission, validate or construct the domain value, then execute
all repository operations in one `store.UnitOfWork`. As the first transaction
callback step, call `helpers.BindTenant`; pass its returned context to every
tenant repository call. Never call GORM from the service.

In `adapters/postgres`, resolve the transaction with `store.Work(ctx,
r.uow.DB())`, require an active transaction and tenant scope, and include the
workspace predicate in every query even though RLS is enabled. Keep SQL/GORM
models in `internal/platform/database/models`. Add a model through the
repository's two-step migration process: GORM `AutoMigrate` for additive
structure, then Goose SQL for constraints, backfills, and RLS policies. Never
make the API migrate at startup.

For read-modify-write operations, use database concurrency control such as a
conditional update with a `RowsAffected` check, row lock, or unique constraint;
a process mutex cannot protect multiple API instances.

## 4. Add the HTTP adapter

Keep request and response DTOs in
`adapters/handlers/dto`. The DTO package may depend on the resource domain and
HTTP utilities, but not on services, GORM, or Fiber. In the handler, bind
strictly, validate untrusted fields, obtain actor/workspace identity from
trusted sources, derive a bounded `context.Context` from `c.Context()`, call one
inbound use case, and map the result through `internal/platform/httpresponse`.
Use `PageMappedWithCount` for workspace lists with a scoped total; return an
empty JSON array for an empty page.

Use resource routes and the established response envelope. Register routes
from the module's `RegisterTenantRoutes` function; do not mount an unscoped
route or bypass the workspace JWT middleware.

## 5. Wire and document it

Add the service and repository to the shared runtime in
`internal/adapters/bootstrap/runtime.go`, expose the service from `bootstrap.App`
only if Go callers need it, and register its routes in
`internal/adapters/bootstrap/tenant_api.go`. Update the route table and a
request example in [HTTP API](http-api.md), architecture docs, and the
Postman collection when the public contract changes. Keep configuration and
startup wiring explicit.

## 6. Verify the boundaries

- Add focused domain and handler tests for validation, mapping, status codes,
  malformed input, and authorization failures.
- Use PostgreSQL integration tests for transaction behavior, migrations, RLS,
  cross-workspace isolation, pagination counts, and concurrent writes.
- From the repository root, run `gofmt` on changed Go files, then `go vet
  ./...`, `go build ./...`, `go test -count=1 ./...`, and
  `go test -race -count=1 ./...`. Run the integration suite against a
  disposable PostgreSQL instance when database behavior changed.
- Review that domain/services have no Fiber or GORM dependencies, every
  tenant query is scoped, and API startup still verifies schema readiness
  without running migrations.

See [AGENTS.md](../AGENTS.md) for the full project conventions and verification
commands.
