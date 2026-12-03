# Database lifecycle and recovery

This service owns one PostgreSQL `database/sql` pool through its shared
bootstrap runtime. `bootstrap.NewApp` callers close it with `App.Close`; the
HTTP API closes it from Fiber shutdown. Startup checks the connection within
five seconds and verifies the tenant schema and RLS configuration before the
application is returned. Schema migrations remain a separate deployment step.

## Probes and pool behavior

| Route | Meaning | Database required |
| --- | --- | --- |
| `GET /health` | Process liveness | No |
| `GET /readyz` | PostgreSQL readiness | Yes; bounded to two seconds |

`/healthz` was removed. Update load balancer and orchestrator probes to use
`/health` for liveness and `/readyz` for readiness. A readiness failure returns
`503` with a generic response. It logs a failure category and bounded-pool
statistics (`open_connections`, `in_use_connections`, `idle_connections`,
`wait_count`, `wait_duration`) without logging the DSN, SQL, parameters, or
tenant identifiers. These statistics are emitted on failed readiness checks;
the application does not expose a metrics endpoint.

PostgreSQL pools discard broken sessions and can establish replacement
connections when the database accepts connections again. A probe can report a
transient `503` while a dead session is discarded; allow the next bounded
readiness probe to confirm recovery. A successful probe checks connectivity,
not schema migration state after startup, write capacity, or application-level
workloads.

The default pool configuration is 25 open connections, 10 idle connections,
five-minute maximum connection lifetime, and one-minute maximum idle time.
Override the values with `APP_DATABASE_MAX_OPEN_CONNS`,
`APP_DATABASE_MAX_IDLE_CONNS`, `APP_DATABASE_CONN_MAX_LIFETIME`, and
`APP_DATABASE_CONN_MAX_IDLE_TIME`. Set the open-connection limit using the
aggregate budget across every replica and any migration or administrative
clients. The repository does not define a deployment replica count, database
connection budget, proxy/pooler mode, or TLS policy; deployment owners must set
and verify those values for their environment.

## Transactions and retries

Services own transactions through `store.UnitOfWork`. A callback error, panic,
or canceled context rolls back; commit failures are returned to the caller.
PostgreSQL serialization failures (`40001`) and deadlocks (`40P01`) are the only
database failures eligible for retry. `store.Retry` uses at most three attempts
with full-jitter backoff from a 20 ms base up to a 200 ms ceiling. A use case
must opt in explicitly and retry its entire fresh unit of work. No current
application service opts in automatically.

Connection loss while committing can leave the transaction outcome unknown.
It is surfaced and is never automatically replayed. Reconcile such an outcome
by reading the affected resource or using a business key/unique constraint
specific to that operation; this project does not provide a generic ambiguous
commit reconciliation API. Do not place network calls or event publication
inside a transaction callback.

## Events and delivery limits

`user.created.v1` is published synchronously through an in-process event bus
after the user transaction commits. The current subscriber writes a log entry;
there is no durable broker, replay, or persistent deduplication record. The
publisher is best effort, and duplicate log lines are possible if the publish
operation is invoked more than once. This is not an exactly-once delivery
guarantee and does not establish idempotency for a future state-changing
consumer.

## Operational facts still to establish

Before treating recovery behavior as a deployment guarantee, record and test
the target PostgreSQL/proxy versions, replica count and aggregate connection
budget, TLS requirements, request and database timeout policy, availability
targets, backup and restore owner, and the restore procedure. The repository
contains local disposable PostgreSQL tooling, but it does not define a
production backup/restore owner or recovery-time/recovery-point target.

The integration suite demonstrates recovery after a pooled PostgreSQL backend
is terminated and then allowed to reconnect. It does not simulate every proxy,
network partition, failover, or server restart behavior in a deployment.
