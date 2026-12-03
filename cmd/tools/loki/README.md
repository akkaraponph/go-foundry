# Local Loki logging stack

Set `GRAFANA_ADMIN_PASSWORD` in the repository's gitignored `.env` or in your shell. Start Loki, Grafana Alloy, and Grafana from the repository root.

```sh
docker compose --env-file .env -p go-foundry-logging -f cmd/tools/loki/docker-compose.yaml up -d
curl -fsS http://localhost:3100/ready
```

Once Loki is ready and the [API prerequisites](../../../docs/README.md#run-locally) are configured, start the API with direct Loki push enabled.

```sh
APP_LOG_LOKI_ENABLED=true APP_LOG_LOKI_URL=http://localhost:3100 go run ./cmd/api
```

To enable direct push across local API restarts, save `APP_LOG_LOKI_ENABLED=true` and `APP_LOG_LOKI_URL=http://localhost:3100` in `.env`. When Alloy collects the API container's JSON stdout, set `APP_LOG_LOKI_ENABLED=false` to avoid duplicate entries.

Sign in to Grafana at <http://localhost:3001> with the configured password and the default username `admin` (or your `GRAFANA_ADMIN_USER`). In **Explore**, choose the provisioned **Loki** data source and run one of these queries.

- `{app="go-foundry"}` for logs pushed by `cmd/api`, including `HTTP server listening` and `HTTP server shut down` at the default info level
- `{job="docker"}` for container logs collected by Alloy. JSON lines (zap output from `cmd/api` in a container) also get `level`, `service`, and `environment` labels, for example `{job="docker", service="go-foundry", level="error"}`

Loki readiness is at <http://localhost:3100/ready>; Alloy's UI is at <http://localhost:12345>.

Stop the stack while keeping stored volumes:

```sh
docker compose --env-file .env -p go-foundry-logging -f cmd/tools/loki/docker-compose.yaml down
```

Pass `--volumes` only when you intend to delete persisted Loki, Alloy, and Grafana data. This loopback-only development stack disables Loki authentication; set `APP_LOG_LOKI_USERNAME` and `APP_LOG_LOKI_PASSWORD` when targeting an authenticated Loki deployment.
