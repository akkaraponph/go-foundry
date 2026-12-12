# Backend developer guide

This Go modular monolith runs a Fiber v3 HTTP API (`cmd/api`) backed by PostgreSQL. It has one runtime mode: bearer-JWT-authenticated endpoints under `/workspaces`, `/invitations` and `/notifications`. Tenant resources use Row-Level Security. The service also provides control-plane membership and inbox operations and the `/health` and `/readyz` probes. The earlier in-memory `legacy` mode was removed. The same services are available to Go callers through `bootstrap.NewApp(ctx, cfg, logger)`.

## Run locally

From the repository root, use Go 1.27.4 or a newer compatible toolchain. Declared dependencies (`fiber/v3`, `samber/mo`, `viper`, `zap`, `gorm`, `goose/v3`, `jwt/v5`, `x/crypto`) live in [go.mod](../go.mod). The server needs a UTF-8 database on PostgreSQL 18 or newer (the integration suite targets 19) and JWT settings; configuration is validated at startup.

1. Follow [cmd/tools/README.md](../cmd/tools/README.md) to start local PostgreSQL and set local-only DSNs/JWT values in the ignored `.env` file.
2. Run `go run ./cmd/tools/dbsetup` to create the separate migrator/runtime roles, apply forward migrations, and verify runtime readiness. The server never migrates the schema at startup.
3. Start the API and use `go run ./cmd/tools/devtoken -name "Local Dev" -email dev@example.test -print-token` when you need a local user and bearer token. The guide contains the workspace/todo `curl` smoke flow.

```sh
go run ./cmd/api
```

Startup stops with a descriptive error if the configuration is invalid, PostgreSQL is unreachable, the tenant schema or its RLS policies are missing, or the runtime role could bypass RLS. Users are global rows with no HTTP endpoint; insert them out of band (or call `bootstrap.NewApp(...).Users.CreateUser`) before issuing tokens whose subject is their ID.

Check that the server is responding on the default `:3000` address:

```sh
curl -fsS http://localhost:3000/health
curl -fsS http://localhost:3000/readyz
```

The response envelope carries `"data":{"status":"ok"}`. Configuration loads from an optional `config.yaml` in the working directory; `config.example.yaml` shows its format. To use a different port or bind to a specific interface, set `APP_HTTP_ADDR` or `HTTP_ADDR` (`APP_HTTP_ADDR` takes precedence when both are set):

```sh
HTTP_ADDR=127.0.0.1:8080 go run ./cmd/api
```

Set `APP_CONFIG_FILE` to require a YAML file at an explicit path. Invalid configuration stops startup.

For local settings and secrets, copy `.env.example` to `.env`; the file is gitignored and loaded at startup. Variables already set in the shell take precedence over `.env`, which takes precedence over `config.yaml` and defaults. Set `APP_ENV_FILE` to require a different file.

```sh
cp .env.example .env
```

For local PostgreSQL 18, Grafana Loki + Alloy + Grafana, and Redpanda Docker Compose stacks, see [cmd/tools/README.md](../cmd/tools/README.md).

### Logging and Loki

Logs are written by [zap](../internal/platform/logging/logging.go) as JSON to stdout (`log.format: console` for development). Every entry carries `service` and `environment` fields from `log.service` and `log.environment` (`APP_LOG_SERVICE`, `APP_LOG_ENVIRONMENT`). The bootstrap passes the configured `slog` logger to the event bus, the user-created observer, and the HTTP error handler; remaining package-level `slog` calls go through the same logger. Request bodies are not logged.

There are two ways to get logs into Loki. When the API runs in a container, its JSON stdout is collected by Grafana Alloy (see [cmd/tools/loki](../cmd/tools/loki/README.md)), which promotes `level`, `service`, and `environment` to labels; leave `log.loki.enabled` off in that setup to avoid duplicates. When the API runs on the host with `go run`, push directly by enabling `log.loki` in `config.yaml` or via environment variables:

```sh
APP_LOG_LOKI_ENABLED=true APP_LOG_LOKI_URL=http://localhost:3100 go run ./cmd/api
```

Entries are batched per level (`{app="go-foundry", level="info"}` plus configured `labels`) and pushed to `/loki/api/v1/push`. Logging never blocks a request: when the queue is full, entries are dropped and counted. A 429 or 5xx response is retried twice, and other failures are reported on stderr. On shutdown, pending entries are flushed for up to 5 seconds. Put credentials in `APP_LOG_LOKI_USERNAME` and `APP_LOG_LOKI_PASSWORD`, never in the URL.

Press Ctrl+C to stop the server. The [API entry point](../cmd/api/main.go) handles `SIGINT` and `SIGTERM` and gives graceful shutdown up to 10 seconds.

## Work with the project

- [HTTP API](http-api.md) covers requests, responses, validation, pagination, rate limits, and examples for `/health`, `/workspaces`, and the workspace-scoped todo, label, project, milestone, journal, and reading list routes; [OpenAPI](openapi.yaml) is the machine-readable contract.
- [Add an API resource](adding-api-resource.md) walks through the domain, ports, service, PostgreSQL adapter, Fiber handler, bootstrap wiring, and verification steps for a new workspace-scoped resource.
- [Database lifecycle and recovery](database-lifecycle.md) documents probe behavior, pool bounds, transaction retry limits, event delivery limits, and deployment facts that still need confirmation.
- [Architecture and Go services](architecture/architecture.md) maps runtime entry points, module boundaries, port contracts, the single PostgreSQL `UnitOfWork` transaction standard, RLS multi-tenancy, and the `user.created.v1` event.
- [Database migrations](../internal/platform/database/migrations/README.md) explains the two-step GORM `AutoMigrate` + Goose SQL workflow.
- [Local infrastructure tools](../cmd/tools/README.md) documents the localhost Docker Compose stacks.
- [Repository instructions](../AGENTS.md) describe working conventions and task-specific engineering harnesses in `ai-context/`.

## Verify changes

Format changed Go files with `gofmt`, then run these checks from the repository root:

```sh
go vet ./...
go build ./...
go test -count=1 ./...
go test -race -count=1 ./...
```

The [bootstrap tests](../internal/adapters/bootstrap/tenant_api_test.go) cover the HTTP shell that needs no database (security headers, rate limits, error handling, startup validation). Everything that touches PostgreSQL is verified in [`tests/integration`](../tests/integration) against a real server: the [unit of work](../tests/integration/unit_of_work_test.go), [tenant scoping and RLS](../tests/integration/tenant_scope_test.go), the [resource services](../tests/integration/tenant_resources_test.go) including concurrent updates, the [user service](../tests/integration/user_service_test.go) (case-insensitive uniqueness under concurrency and post-commit events), and [`NewApp` plus the HTTP routes](../tests/integration/app_test.go).

To run the PostgreSQL integration tests against a running PostgreSQL 19 instance (the local Compose stack uses PostgreSQL 18, so point the DSN at a separate PostgreSQL 19 instance; the suite creates and drops its own databases and roles, so the DSN needs `CREATEDB` and `CREATEROLE`):

```sh
TEST_DATABASE_ADMIN_DSN="postgres://hexagonal:<password>@127.0.0.1:5432/hexagonal_test?sslmode=disable" \
  go test -tags=integration -count=1 ./tests/integration/...
```
