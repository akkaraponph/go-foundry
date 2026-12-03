# Backend developer guide

This Go modular monolith runs a Fiber v3 HTTP API (`cmd/api`) supporting two runtime modes: `legacy` (default, serving users, journal entries, and reading list items backed by in-memory repositories) and `tenant` (`APP_RUNTIME_MODE=tenant`, serving PostgreSQL-backed, bearer-JWT-authenticated `/workspaces` endpoints with Row-Level Security readiness checks). It also exposes Todo, Journal, and Reading List Go ports through `bootstrap.NewApp()`.

## Run locally

From the repository root, use Go 1.27.4 or a newer compatible toolchain. Declared dependencies (`fiber/v3`, `samber/mo`, `viper`, `zap`, `gorm`, `goose/v3`, `jwt/v5`, `x/crypto`) live in [go.mod](../go.mod). The HTTP server starts without external services:

```sh
go run ./cmd/api
```

In another terminal, check that the server is responding on the default `:3000` address:

```sh
curl -fsS http://localhost:3000/healthz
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

Entries are batched per level (`{app="golang-hexagonal-base", level="info"}` plus configured `labels`) and pushed to `/loki/api/v1/push`. Logging never blocks a request: when the queue is full, entries are dropped and counted. A 429 or 5xx response is retried twice, and other failures are reported on stderr. On shutdown, pending entries are flushed for up to 5 seconds. Put credentials in `APP_LOG_LOKI_USERNAME` and `APP_LOG_LOKI_PASSWORD`, never in the URL.

Press Ctrl+C to stop the server. The [API entry point](../cmd/api/main.go) handles `SIGINT` and `SIGTERM` and gives graceful shutdown up to 10 seconds.

## Work with the project

- [HTTP API](http-api.md) covers requests, responses, validation, pagination, rate limits, and examples for `/healthz`, `/users`, `/journal-entries`, and `/reading-list-items`.
- [Architecture and Go services](architecture.md) maps runtime entry points, module boundaries, port contracts, in-memory transactions, PostgreSQL + RLS multi-tenancy, and the `user.created.v1` event.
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

The [HTTP tests](../internal/adapters/bootstrap/api_test.go) and module handler tests ([journal](../internal/modules/journal/adapters/handlers/handler_test.go), [reading list](../internal/modules/reading_list/adapters/handlers/handler_test.go)) exercise registered routes through Fiber. The [service lifecycle tests](../internal/adapters/bootstrap/app_test.go) call Todo, Journal, and Reading List through their Go ports, and the [repository transaction test](../internal/adapters/repositories/transaction_test.go) exercises commit and rollback across shared in-memory stores.

To run the PostgreSQL migration, workspace lifecycle, and RLS isolation integration tests against a running PostgreSQL instance:

```sh
TEST_DATABASE_ADMIN_DSN="postgres://hexagonal:<password>@127.0.0.1:5432/hexagonal?sslmode=disable" \
  go test -tags=integration -count=1 ./tests/integration/...
```
