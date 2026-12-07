# Business module and hexagonal architecture

Use this harness when adding or changing a business module under
`internal/modules/`. Read it with the task-specific harnesses listed in
`AGENTS.md`; this file describes module boundaries and layer responsibilities,
while those files carry the transaction, HTTP, database, and context details.

## Existing module shape

This repository is a modular monolith. Business capabilities are grouped by
module, and each module owns its domain behavior, application contracts, use
cases, and adapters. The current layout includes:

```text
internal/modules/
├── core/          # Shared User and Todo domain/contracts/services
├── tenant/        # Workspace lifecycle, membership, authorization and RBAC
├── todo/          # Workspace-scoped todo use cases and adapters
├── journal/       # Workspace-scoped journal entries
└── reading_list/  # Workspace-scoped saved reading items
```

The feature modules `journal`, `reading_list`, and `todo` are useful references
for a tenant-scoped resource. For example, `journal` owns `domain.Entry`, its
`TenantEntryService` and `TenantEntryRepository` ports, the service that
authorizes and binds workspace scope, a PostgreSQL repository, and HTTP
handlers/DTOs. `reading_list` follows the same flow for `domain.Item`. These
are concrete names and layouts from this repository; do not copy unrelated
module structures from other codebases.

Create only packages needed for the feature. A typical module looks like:

```text
internal/modules/<feature>/
├── domain/                  # Feature entities, values, validation, errors
├── ports/                   # Inbound/outbound contracts and use-case types
├── services/                # Application orchestration
└── adapters/
    ├── handlers/            # HTTP transport and route registration
    │   └── dto/             # Request/response wire types and mappers
    └── postgres/            # PostgreSQL implementation of repository ports
```

Some existing modules use `adapters/repositories/` or
`adapters/repository/`; follow the feature's established package and bootstrap
imports rather than renaming packages for uniformity. Add other adapters only
when a real integration requires them.

## Dependency direction and ownership

Dependencies point inward:

```text
HTTP and persistence adapters -> feature ports and domain
feature services              -> feature ports, domain, shared/platform contracts
feature ports                 -> feature domain and shared contracts
feature domain                -> own domain and standard-library packages
bootstrap                     -> modules and adapters (composition only)
```

- A module owns its business rules, persistence mapping, and use-case
  contracts. Do not reach into another module's repository, service, handler,
  or persistence model.
- `internal/adapters/bootstrap` is the composition root. It constructs the
  shared `*store.UnitOfWork`, repositories, services, event bus, and HTTP
  routes. Keep business decisions out of bootstrap.
- `internal/modules/core` provides contracts and types that are genuinely
  shared by current modules, such as `UserID`, `TenantID`, workspace access,
  and the core User/Todo concepts. Reuse these where appropriate; do not turn
  `core` into a dumping ground for one feature's concepts.
- Tenant authorization is shared through the workspace authorizer contract
  (`core/ports.WorkspaceAuthorizer`, commonly aliased by a feature's ports).
  A tenant feature must authorize the actor and requested workspace before
  accessing protected data.
- Coordinate cross-module use cases through explicit consumed ports or
  domain/integration events. The user-created event is an existing example;
  event delivery and outbox rules are in `internal-eventbus-harness.md` and
  `eda-harness.md`.

## Layer responsibilities

- **Domain:** represent feature concepts and deterministic invariants. It may
  use standard-library types such as `time.Time`, but must not depend on
  Fiber, GORM, HTTP, database models, or application services. Keep domain
  errors free of HTTP status codes.
- **Ports:** declare contracts where they are consumed. Use feature domain
  types for feature data and `context.Context` on I/O-facing methods. Keep
  inbound service contracts distinct from outbound repository contracts when
  the feature needs both.
- **Services:** implement named use cases, authorize access, apply domain
  rules, coordinate ports, and own transaction boundaries. Services do not
  call GORM or Fiber. For workspace-scoped PostgreSQL use cases, follow
  `store-transactor-harness.md`: authorize first, open `UnitOfWork`, bind the
  tenant immediately, and pass the bound transaction context to every
  repository call.
- **Repositories:** implement the feature's outbound port, translate between
  database models and domain values, and keep SQL/GORM details in the adapter.
  Tenant repositories must require the bound transaction and tenant scope and
  include the tenant predicate in every query.
- **Handlers:** bind and validate untrusted transport input, obtain trusted
  actor/workspace identity, call one use case, and map results to HTTP. Keep
  request/response DTOs in the handler's `dto` subpackage; see
  `fiberv3-harness.md` for Fiber and response conventions.

## Ports and naming

Define interfaces at the boundary where they are consumed, and wire concrete
implementations explicitly in bootstrap. Prefer small, resource-specific
contracts over generic CRUD repositories.

Name persistence port methods explicitly for their resource. The current
journal contract uses `CreateJournalEntry`, `GetJournalEntryByID`,
`ListJournalEntries`, and related methods on `TenantEntryRepository`; the
reading list contract uses `CreateReadingListItem`, `GetReadingListItemByID`,
and related methods on `TenantItemRepository`. This makes the operation's
resource clear even when several ports are used together.

Inbound service methods may use concise use-case names when the interface
already names the resource: `TenantEntryService.Create` creates a journal
entry, and `TenantItemService.Create` creates a reading list item. Use
feature-specific input and result types such as `EntryInput`/`EntryPage` and
`ItemInput`/`ItemPage`. Keep port contracts free of Fiber and persistence
record types.

## Type and constructor naming convention

For a new module or a feature being deliberately brought into this convention,
prefix the concrete layer types and constructors with the feature name. For a
reading-list feature, use names like:

| Role | Name |
| --- | --- |
| HTTP handler type | `ReadingListHandler` |
| Application service type | `ReadingListService` |
| Repository adapter type | `ReadingListRepository` |
| Domain type | `ReadingListDomain` |
| Transport DTO type | `ReadingListDto` |
| Handler constructor | `NewReadingListHandler` |
| Service constructor | `NewReadingListService` |
| Repository constructor | `NewReadingListRepository` |
| Service interface | `IReadingListService` |
| Repository interface | `IReadingListRepository` |
| Dependency struct | `ReadingListDeps` |

Use the same `<Feature>` prefix for the equivalent roles in other modules.
Keep interfaces in the package where they are consumed, and keep
`ReadingListDeps` package-local to the layer whose constructor consumes it.
Use a dependency struct when it makes a constructor clearer; do not create a
single struct that couples handler, service, and repository dependencies.
Name receiver variables for their layer (`h`, `s`, `r`) and keep dependencies
typed as the relevant interfaces. Continue to use resource-specific repository
methods, such as `CreateReadingListItem`, rather than generic CRUD names.

The Todo, Journal, Reading List and Workspace modules already follow this
convention: `TodoHandler`/`NewTodoHandler`, `JournalService`/`NewJournalService`,
`ReadingListRepository`/`NewReadingListRepository`, and so on. The Workspace
control plane uses `WorkspaceApplicationService`, because `WorkspaceService`
is the consumed port in `tenant/ports`; its repository is `WorkspaceRepository`
and its handler `WorkspaceHandler`. Inbound methods stay concise when the
consumed interface identifies the resource, while persistence port methods stay
resource-specific.

The former generic names (`Handler`, `NewHandler`, `TenantService`,
`NewTenantService`, `Repository`, `NewRepository`, `TodoRepositoryImpl`,
`TenantHandler`, `Service`, `HandlerDependencies`, `TenantRepositoryImpl`) remain
as deprecated aliases and wrappers in each package's `compat.go`. New code must
use the canonical names. Do not perform unrelated renames outside a task that
includes a naming migration.

## Tenant-scoped use case example

A journal or reading-list write follows this sequence:

1. Check the incoming context and authorize the actor for the workspace and
   required permission.
2. Validate or construct the domain value using feature rules.
3. Open `s.uow.UnitOfWork(ctx, func(txCtx context.Context) error { ... })`.
4. Call `helpers.BindTenant(txCtx, s.uow, access)` as the first callback step.
5. Call resource-specific repository methods with the returned context and
   authorized tenant ID.
6. Return the result only after the unit of work commits successfully.

Keep the callback short. Do not perform network calls, publish events, or start
goroutines inside it. For read-modify-write operations, use database-level
concurrency control such as a conditional update and `RowsAffected` check; see
the transaction harness for details.

## Adding a module or use case

1. Identify the owning business boundary and the existing shared contracts it
   can reuse.
2. Add only the required domain types, ports, and service behavior.
3. Implement the outbound adapter and handler/DTO adapter only when needed.
4. Wire dependencies and routes in bootstrap; keep modules isolated from each
   other's internal packages.
5. Add focused tests at the layer where behavior can be verified. Use
   PostgreSQL integration tests for transactions, migrations, RLS, and
   concurrent database behavior.
6. Update architecture/API docs and the Postman collection when the public
   HTTP contract changes, as required by `AGENTS.md`.

Follow the current source and project-level `AGENTS.md` if an example in this
harness becomes stale. Do not add empty scaffolding for possible future
features or perform unrelated module-wide renames.
