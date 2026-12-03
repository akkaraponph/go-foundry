CDC outbox pattern

# Local pgstream CDC

This independent development stack streams PostgreSQL changes for
`public.outbox_events` to the `outbox.events` Kafka topic on Redpanda. It starts
a dedicated PostgreSQL 18 instance with logical WAL and `wal2json`, Redpanda and
its console, and pgstream. It does not connect
to the application's existing database or implement an outbox publisher.
pgstream emits its own WAL event format; consumers must interpret it.

From the repository root, copy `cmd/tools/env.example` to `.env` if needed, set
`POSTGRES_PASSWORD`, and add the following connection string to `.env`, replacing
the user, password, and database to match `POSTGRES_USER`, `POSTGRES_PASSWORD`,
and `POSTGRES_DB`:

```dotenv
PGSTREAM_POSTGRES_LISTENER_URL=postgres://hexagonal:YOUR_PASSWORD@gofoundary-pgstream-db:5432/hexagonal?sslmode=disable
```

URL-encode special characters in the username, password, and database name in
the connection string. The URL uses the Compose service name, not `localhost`.

```sh
docker compose --env-file .env -f cmd/tools/pgstream/docker-compose.yaml up -d --build
docker compose --env-file .env -f cmd/tools/pgstream/docker-compose.yaml logs -f gofoundary-pgstream
```

PostgreSQL is available on `127.0.0.1:5433` (override with
`PGSTREAM_POSTGRES_PORT`); Redpanda's Kafka API is on `127.0.0.1:19092` and
its console on `http://127.0.0.1:18080`. Stop any other stack using those
Redpanda ports before starting this one. The existing Redpanda Compose file is
included, but this stack has its own project and volumes.

The Compose source enables PostgreSQL's `wal2json` output plugin explicitly,
because PostgreSQL 18.6 and later restrict which output plugins replication
roles may load. The decoder includes only `public.outbox_events`; the feed still
contains pgstream's WAL event envelope and is not itself the application event
contract. This stack demonstrates capture and broker delivery, not stable
`user.created.v1` mapping or at-least-once recovery guarantees. It streams new
changes and does not snapshot existing rows. `--init` creates pgstream schema
objects and a logical replication slot on the source. A stopped consumer can
cause PostgreSQL to retain WAL, so monitor disk use while the slot exists.

Stop the stack with:

```sh
docker compose --env-file .env -f cmd/tools/pgstream/docker-compose.yaml down
```

Named volumes remain unless `--volumes` is explicitly passed. See the upstream
[Kafka tutorial](https://github.com/xataio/pgstream/blob/main/docs/tutorials/postgres_kafka.md)
for event configuration and replication details.
