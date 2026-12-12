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
must opt in explicitly and retry its entire fresh unit of work. User creation
opts in to this retry policy.

Connection loss while committing can leave the transaction outcome unknown.
It is surfaced and is never automatically replayed. Reconcile such an outcome
by reading the affected resource or using a business key/unique constraint
specific to that operation; this project does not provide a generic ambiguous
commit reconciliation API. Do not place network calls or event publication
inside a transaction callback.

## Events and delivery limits

The shared runtime persists a `user.created.v1` outbox record in the same
transaction as the new user. Constructors that omit the outbox do not provide
that persistence. After commit, the runtime also publishes synchronously through
an in-process event bus; its subscriber writes a log entry. This publisher is
best effort, and duplicate log lines are possible.

The outbox record does not by itself deliver an event to a broker. The [optional
application CDC relay](../cmd/tools/README.md#optional-pgstream-outbox-relay)
and the [separate proof stack](../cmd/tools/pgstream/README.md) document their
setup and limitations. Neither establishes an exactly-once guarantee or durable
deduplication for a future state-changing consumer.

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

## Collaboration readiness

Run migrations through `00007` before rollout. Startup checks all 15 tables,
nine finalized tenant columns and RLS policies, the active-owner index,
the recurrence constraint and three collaboration uniqueness indexes.
The inbox joins the originating transaction and starts no background work.
See [collaboration transactions](architecture/architecture.md#collaboration-transactions).
