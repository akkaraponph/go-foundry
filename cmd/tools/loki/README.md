# Local Loki logging stack

Start Loki, Grafana Alloy, and Grafana from the repository root (requires `GRAFANA_ADMIN_PASSWORD` in `.env` or the shell environment):

```sh
GRAFANA_ADMIN_PASSWORD=change-me-locally docker compose -f cmd/tools/loki/docker-compose.yaml up -d
```

Push structured application logs from `cmd/api` directly to Loki:

```sh
APP_LOG_LOKI_ENABLED=true APP_LOG_LOKI_URL=http://localhost:3100 go run ./cmd/api
```

Grafana listens on <http://localhost:3001> so `cmd/api` can remain on `:3000`. Loki's data source is provisioned automatically. In Grafana **Explore**, choose **Loki** and query:

- `{app="golang-hexagonal-base"}` for logs pushed by `cmd/api`
- `{job="docker"}` for container logs collected by Alloy. JSON lines (zap output from `cmd/api` in a container) also get `level`, `service`, and `environment` labels, for example `{job="docker", service="golang-hexagonal-base", level="error"}`

Loki readiness is at <http://localhost:3100/ready>; Alloy's UI is at <http://localhost:12345>.

Stop the stack while keeping stored volumes:

```sh
docker compose -f cmd/tools/loki/docker-compose.yaml down
```

Pass `--volumes` only when you intend to delete persisted Loki, Alloy, and Grafana data. This loopback-only development stack disables Loki authentication; set `APP_LOG_LOKI_USERNAME` and `APP_LOG_LOKI_PASSWORD` when targeting an authenticated Loki deployment.
