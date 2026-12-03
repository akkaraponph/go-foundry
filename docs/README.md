# Backend developer guide

This Go scaffold runs a Fiber v3 HTTP API for user registration and lookup. It also provides Todo, Journal, and Reading List services for callers inside the Go module. Both entry points use in-memory repositories, so records last only for the lifetime of the app instance.

## Run locally

From the repository root, use Go 1.27.4 or a newer compatible toolchain. The required Go version and the Fiber and `samber/mo` versions are declared in [go.mod](../go.mod). The app uses process memory and can start without a database or message broker.

```sh
go run ./cmd/api
```

In another terminal, check that the server is responding. The default listen address is `:3000`.

```sh
curl -fsS http://localhost:3000/healthz
```

The response is `{"status":"ok"}`. Configuration loads from an optional `config.yaml` in the working directory; `config.example.yaml` shows its format. To use a different port or bind to a specific interface, set `APP_HTTP_ADDR` or the existing `HTTP_ADDR` when starting the server. The prefixed variable takes precedence when both are set.

```sh
HTTP_ADDR=127.0.0.1:8080 go run ./cmd/api
```

Set `APP_CONFIG_FILE` to require a YAML file at an explicit path. Invalid configuration stops startup.

For local settings and secrets, copy `.env.example` to `.env`; the file is gitignored and loaded at startup. Variables already set in the shell take precedence over `.env`, which takes precedence over `config.yaml` and the defaults. Set `APP_ENV_FILE` to require a different file. The loader reads single-line `KEY=VALUE` entries with optional `export`, quotes, and `#` comments.

```sh
cp .env.example .env
```

### Logging and Loki

Logs are written by [zap](../internal/platform/logging/logging.go) as JSON to stdout (`log.format: console` for development). Existing `slog` calls go through the same logger. To also push logs to Grafana Loki, enable the `log.loki` section shown in `config.example.yaml`, or set environment variables:

```sh
APP_LOG_LOKI_ENABLED=true APP_LOG_LOKI_URL=http://localhost:3100 go run ./cmd/api
```

Entries are batched per level (`{app="golang-hexagonal-base", level="info"}` plus your `labels`) and pushed to `/loki/api/v1/push`. Logging never blocks a request: when the queue is full, entries are dropped and counted. A 429 or 5xx response is retried twice, and other failures are reported on stderr. On shutdown, pending entries are flushed for up to 5 seconds. Put credentials in `APP_LOG_LOKI_USERNAME` and `APP_LOG_LOKI_PASSWORD`, not in the URL.

Press Ctrl+C to stop the server. The [API entry point](../cmd/api/main.go) also handles `SIGTERM` and gives graceful shutdown up to 10 seconds.

## Work with the project

- [HTTP API](http-api.md) covers requests, responses, validation, pagination, and examples for the routes registered by the server.
- [Architecture and Go services](architecture.md) maps the runtime packages and explains service contracts, in-memory transactions, and the user-created event.
- [Repository instructions](../AGENTS.md) describe the intended module layout and point to task-specific engineering guidance.

## Verify changes

Run these checks from the repository root. Format changed Go files with `gofmt` before running the checks.

```sh
go vet ./...
go build ./...
go test -count=1 ./...
go test -race -count=1 ./...
```

The [HTTP tests](../internal/bootstrap/api_test.go) exercise the registered routes through Fiber. The [service lifecycle tests](../internal/adapters/bootstrap/app_test.go) call Todo, Journal, and Reading List through their Go ports. The [repository transaction test](../internal/adapters/repositories/transaction_test.go) exercises commit and rollback across two repositories.
