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
docker compose -f cmd/tools/docker-compose.yaml up -d

# Individual stacks
docker compose -f cmd/tools/postgresql/docker-compose.yaml up -d
docker compose -f cmd/tools/loki/docker-compose.yaml up -d
docker compose -f cmd/tools/redpanda/docker-compose.yaml up -d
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
docker compose -f cmd/tools/docker-compose.yaml down
```

Pass `--volumes` only when you intend to permanently delete persisted local container data.
