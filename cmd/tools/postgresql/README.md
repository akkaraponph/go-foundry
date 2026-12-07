# Local PostgreSQL

From the repository root, copy `cmd/tools/env.example` to `.env` if needed and
set `POSTGRES_PASSWORD`. Do not overwrite an existing `.env`. The defaults are
user and database `hexagonal`, with PostgreSQL listening on `127.0.0.1:5432`.
Override these with `POSTGRES_USER`, `POSTGRES_DB`, and `POSTGRES_PORT` in `.env`.

```sh
docker compose --env-file .env -f cmd/tools/postgresql/docker-compose.yaml up -d
docker compose --env-file .env -f cmd/tools/postgresql/docker-compose.yaml ps
docker compose --env-file .env -f cmd/tools/postgresql/docker-compose.yaml exec gofoundary-postgresql sh -c 'psql -U "$POSTGRES_USER" -d "$POSTGRES_DB" -c "SELECT version();"'
```

For a local integration test against this PostgreSQL 18 server, set the DSN to
the configured credentials and port. The test account must be able to create
databases and roles; the Compose-created PostgreSQL user is a superuser. Tests
create and remove separate databases and roles, so use only a disposable local
instance. URL-encode special characters in the DSN credentials.

```sh
TEST_DATABASE_ADMIN_DSN='postgres://hexagonal:YOUR_PASSWORD@127.0.0.1:5432/hexagonal_test?sslmode=disable' \
  go test -tags=integration -count=1 -v ./tests/integration/...
```

The project documentation targets PostgreSQL 19 for integration testing; this
stack uses PostgreSQL 18, so it does not replace verification against 19. Tests
skip when the DSN is absent; check verbose output for skips.

```sh
docker compose --env-file .env -f cmd/tools/postgresql/docker-compose.yaml down
```

The named database volume remains after `down`. Passing `--volumes` deletes it.
