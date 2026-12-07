# Local infrastructure Compose stacks

`cmd/tools` provides local Docker Compose stacks bound to `127.0.0.1` for PostgreSQL, Grafana Loki (+ Alloy + Grafana), and Redpanda (+ Redpanda Console).

## Required credentials

`POSTGRES_PASSWORD` and `GRAFANA_ADMIN_PASSWORD` have no fallback defaults. Copy `cmd/tools/env.example` to `.env` in the repository root (already ignored by `.gitignore`) and set non-empty values before starting PostgreSQL, Loki/Grafana, or the combined stack:

```sh
cp cmd/tools/env.example .env
# Edit .env and set POSTGRES_PASSWORD and GRAFANA_ADMIN_PASSWORD
```

## Start all stacks or a single stack

From the repository root:

```sh
# All local tool stacks
docker compose --env-file .env -f cmd/tools/docker-compose.yaml up -d

# Individual stacks
docker compose --env-file .env -f cmd/tools/postgresql/docker-compose.yaml up -d
docker compose --env-file .env -p go-foundry-logging -f cmd/tools/loki/docker-compose.yaml up -d
docker compose --env-file .env -f cmd/tools/redpanda/docker-compose.yaml up -d
```

## Host endpoints

| Stack | Service | Host address | Notes |
| --- | --- | --- | --- |
| `postgresql` | PostgreSQL 18 | `127.0.0.1:5432` | Override port with `POSTGRES_PORT`; DB/user default to `hexagonal` |
| `loki` | Loki | `http://127.0.0.1:3100` | Matches `log.loki.url` in `config.example.yaml` |
| `loki` | Grafana | `http://127.0.0.1:3001` | Uses `3001` so `cmd/api` can keep `:3000` |
| `loki` | Grafana Alloy UI | `http://127.0.0.1:12345` | Scrapes Docker container logs into Loki |
| `redpanda` | Redpanda Kafka API | `127.0.0.1:19092` | Schema Registry `18081`, HTTP Proxy `18082`, Admin `19644` |
| `redpanda` | Redpanda Console | `http://127.0.0.1:18080` | Override port with `REDPANDA_CONSOLE_PORT` |

## Stop

Stop a stack while keeping its named volumes:

```sh
docker compose --env-file .env -f cmd/tools/docker-compose.yaml down
```

Pass `--volumes` only when you intend to permanently delete persisted local container data.

## Run the API and authenticated workspace smoke flow

Start PostgreSQL 18 from the combined stack, then put local-only passwords and JWT settings in the ignored root `.env`. The admin DSN uses the Compose admin account; the other two DSNs provide distinct role names and passwords for `dbsetup` to create. Use URL-encoded values if a password contains URI-reserved characters.

```dotenv
LOCAL_DB_ADMIN_DSN=postgres://hexagonal:LOCAL_ADMIN_PASSWORD@127.0.0.1:5432/hexagonal?sslmode=disable
MIGRATION_DATABASE_DSN=postgres://hexagonal_migrator:LOCAL_MIGRATOR_PASSWORD@127.0.0.1:5432/hexagonal?sslmode=disable
APP_DATABASE_DSN=postgres://hexagonal_runtime:LOCAL_RUNTIME_PASSWORD@127.0.0.1:5432/hexagonal?sslmode=disable
APP_JWT_ISSUER=go-foundry-local
APP_JWT_AUDIENCE=go-foundry-api
APP_JWT_SECRET=replace-with-at-least-32-local-only-bytes
APP_JWT_TTL=15m
APP_HTTP_ADDR=127.0.0.1:3000
```

Run explicit provisioning/migrations, start the API, and check probes:

```sh
go run ./cmd/tools/dbsetup
go run ./cmd/api
curl -fsS http://localhost:3000/health
curl -fsS http://localhost:3000/readyz
```

In a second terminal, create a local user and print a short-lived token only to the shell variable. Then create a workspace and a todo in it:

```sh
go run ./cmd/tools/devtoken -name "Local Dev" -email dev@example.test -print-token > /tmp/go-foundry-local-token
TOKEN="$(cat /tmp/go-foundry-local-token)"
WORKSPACE=$(curl -fsS -X POST http://localhost:3000/workspaces \
  -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' \
  --data '{"name":"Local workspace"}')
WORKSPACE_ID=$(printf '%s' "$WORKSPACE" | jq -r '.data.id')
curl -fsS -X POST "http://localhost:3000/workspaces/$WORKSPACE_ID/todos" \
  -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' \
  --data '{"title":"First local todo"}'
```

The smoke requests require a valid bearer JWT. Missing or invalid tokens return `401`; a different user's token accessing this workspace returns concealed `404`. To mint for an existing user, use `go run ./cmd/tools/devtoken -user-id <id> -print-token`. Re-running `dbsetup` and `devtoken` with an existing email preserves the database and reports the duplicate; it does not rotate passwords or silently issue a token for another user. See [HTTP API](../../docs/http-api.md) for the full route contract.

## PostgreSQL 19 integration tests

The test-only Compose file has its own service and named volume and defaults to host port `5434`; it does not replace or mount the PostgreSQL 18 application volume.

```sh
TEST_POSTGRES_PASSWORD=local-only-test-password \
  docker compose -p go-foundry-postgresql-test -f cmd/tools/postgresql/docker-compose.test.yaml up -d --wait
TEST_DATABASE_ADMIN_DSN='postgres://hexagonal_test:local-only-test-password@127.0.0.1:5434/hexagonal_test?sslmode=disable' \
  go test -tags=integration -count=1 -v ./tests/integration/...
```

Stop it without deleting its test volume with `docker compose -p go-foundry-postgresql-test -f cmd/tools/postgresql/docker-compose.test.yaml down`. The integration tests create and drop isolated databases and roles, so the test account needs `CREATEDB` and `CREATEROLE`.

### Run the disposable HTTP journey

With the PostgreSQL 19 test service running, use the purpose-built API journey
to exercise migration, test-user provisioning, JWT authentication, workspace
creation, todo create/read/list/update/delete, unauthenticated rejection, and
concealed cross-workspace access:

```sh
TEST_DATABASE_ADMIN_DSN='postgres://hexagonal_test:local-only-test-password@127.0.0.1:5434/hexagonal_test?sslmode=disable' \
  ./cmd/tools/run-api-journey.sh
```

The journey creates a uniquely named database and roles under the supplied
loopback admin database, then removes only those generated test resources. It
refuses a remote host or an admin database name without the `_test` suffix.
JWTs stay in process memory and are never printed. It does not access the
application Compose volume. See [OpenAPI](../../docs/openapi.yaml) for the
machine-readable HTTP contract.

## Optional pgstream outbox relay

The standard PostgreSQL service keeps its original name and named volume. To run its container with logical WAL enabled and attach the optional relay, first provision `CDC_REPLICATION_DSN` through `dbsetup`. The role has `LOGIN REPLICATION`, database `CONNECT`, and access to its isolated `pgstream` metadata schema; it receives no `public` schema or application-table privileges and is not superuser or `CREATEDB`. Put the URL-escaped container-form DSN in ignored `.env`, for example `postgres://hexagonal_cdc:LOCAL_CDC_PASSWORD@gofoundary-postgresql:5432/hexagonal?sslmode=disable`. Then run:

```sh
docker compose --env-file .env -f cmd/tools/docker-compose.yaml \
  -f cmd/tools/pgstream/docker-compose.application.yaml --profile cdc up -d --build --wait \
  gofoundary-postgresql gofoundary-redpanda-0
```

This recreates the PostgreSQL container with `wal_level=logical` while reusing the same `go-foundry-tools_postgres-data` volume; back up local data first if needed. pgstream `1.6.0` initialization creates PostgreSQL event triggers, which require a superuser. After migrations and `dbsetup` create the CDC role, perform this one-time initialization with the local PostgreSQL admin account, and stop it with Ctrl+C after the `logical replication started` line:

```sh
PGSTREAM_POSTGRES_LISTENER_URL='postgres://hexagonal:LOCAL_ADMIN_PASSWORD@gofoundary-postgresql:5432/hexagonal?sslmode=disable' \
  docker compose --env-file .env -f cmd/tools/docker-compose.yaml \
    -f cmd/tools/pgstream/docker-compose.application.yaml --profile cdc \
    run --rm --no-deps -e PGSTREAM_POSTGRES_LISTENER_URL \
    gofoundary-pgstream-application run --init
```

Then start the long-running relay service with the restricted `CDC_REPLICATION_DSN` configured in `.env`:

```sh
docker compose --env-file .env -f cmd/tools/docker-compose.yaml \
  -f cmd/tools/pgstream/docker-compose.application.yaml --profile cdc up -d \
  gofoundary-pgstream-application
```

The pinned pgstream relay filters DML to `public.outbox_events` and writes `outbox.events`. Its initialization also installs database-wide DDL event triggers; unrelated DDL can appear in the feed, so consumers must identify business events by schema, table, and action. The CDC role has `LOGIN REPLICATION`, database `CONNECT`, and access to its isolated `pgstream` schema. It has no public schema or application table privileges, is not superuser or `CREATEDB`, and uses `pgstream` as its database search path. The relay emits insert/update/delete operations, so outbox rows must remain immutable and must not be cleaned up by this setup. A broker interruption can stop pgstream's internal pipeline without making the container exit; inspect relay logs and restart the relay after Redpanda is healthy. Ambiguous broker acknowledgements can duplicate an event; consumers must deduplicate using the stable event ID. Monitor the replication slot and retained WAL, and do not drop the slot or volume as part of routine restart. The standalone [pgstream proof stack](pgstream/README.md) remains isolated from the application database.
