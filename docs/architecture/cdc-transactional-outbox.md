# CDC-Based Transactional Outbox Architecture

## Purpose

Deliver durable integration events in near-real-time from a Go Fiber v3 modular monolith without continuous SQL polling or repetitive GORM polling logs.

## Architecture

```mermaid
flowchart TD
    subgraph APP["Go Fiber v3 - Modular Monolith"]
        OS["Order Service"] --> TX["GORM Transaction<br/>Create order + Create domain event"]
    end
    subgraph DB["PostgreSQL"]
        ORD["orders<br/>Business data"]
        OUT["outbox_events<br/>Domain events"]
        WAL["PostgreSQL WAL"]
        ORD --> WAL
        OUT --> WAL
    end
    TX -->|Same atomic transaction| ORD
    TX -->|Same atomic transaction| OUT
    subgraph CDC["pgstream - CDC Container"]
        CAP["Capture decoded WAL changes"] --> FIL["Filter outbox_events inserts"] --> PUB["Publish to broker"]
    end
    WAL -->|Logical replication - No SQL polling| CAP
    subgraph BROKER["Redpanda / Kafka"]
        TOPIC["outbox.events topic"]
    end
    PUB --> TOPIC
    subgraph CONSUMERS["Event Consumers"]
        INV["Inventory Consumer<br/>IBM Sarama"]
        NOT["Notification Consumer<br/>IBM Sarama"]
        ANA["Analytics Consumer<br/>IBM Sarama"]
    end
    TOPIC --> INV
    TOPIC --> NOT
    TOPIC --> ANA
```

## Technology stack

| Layer | Technology |
|---|---|
| Language | Go |
| HTTP framework | Fiber v3 |
| Architecture | Modular Monolith |
| Database | PostgreSQL |
| ORM | GORM v2 |
| Event architecture | Event-Driven Architecture |
| Reliability pattern | Transactional Outbox |
| Relay strategy | WAL-based CDC |
| CDC engine | pgstream |
| CDC deployment | Independent Docker container |
| Replication | PostgreSQL logical replication |
| Message broker | Redpanda / Apache Kafka |
| Broker client | IBM Sarama |
| Delivery target | At-least-once |
| Consumer strategy | Idempotent consumer |

## Event delivery workflow

1. The order service starts a GORM transaction.
2. Insert the order and its outbox event within the same transaction. Roll back both if either operation fails.
3. PostgreSQL records changes in WAL. Logical decoding exposes committed changes to pgstream.
4. pgstream captures and filters outbox inserts and publishes their CDC representation to the broker.
5. Consumers extract the domain event from the CDC envelope and process it idempotently. Use distinct consumer groups for independent subscribers.

## Architecture objectives

- Atomic persistence of business data and events.
- No continuous outbox SQL polling.
- Separate CDC and GORM debug logs.
- Near-real-time event delivery without a custom polling worker.
- Independent CDC deployment and recovery.

## Reliability and operational constraints

- Enable PostgreSQL logical replication (`wal_level = logical`) and configure replication permissions, slots and table filtering.
- Verify that replication progress is acknowledged only after durable broker delivery. Persist the required checkpoint state.
- Design for duplicate delivery. Use a stable event ID and idempotent consumer processing.
- Validate partition keys and ordering requirements; global ordering is not assumed.
- Monitor replication lag, retained WAL, broker errors and consumer lag.
- Define safe outbox retention and cleanup. Ignore cleanup delete events in the delivery pipeline.
- CDC removes repetitive SQL polling, not all database access or overhead. Initial snapshots and metadata queries may still occur.
- Persistent logical replication may prevent Neon scale-to-zero.

## Acceptance criteria

- A committed order produces a consumable event; a rolled-back transaction does not.
- Broker or CDC interruption does not silently lose committed events within configured retention limits.
- Restart and replay do not duplicate consumer business effects.
- No continuous outbox SELECT queries appear in GORM logs.
- Independent consumer groups receive the intended events.
- Replication lag and WAL retention are observable.

## Validation status

This is a proposed design, not an integration-tested implementation. Topic naming, insert filtering, event envelope mapping, checkpoint behavior and Redpanda compatibility must be verified against the selected pgstream version. The diagram is conceptual; PostgreSQL logical decoding, rather than direct WAL file access, supplies changes to pgstream.

## References

- [pgstream](https://github.com/xataio/pgstream)
- [PostgreSQL WAL](https://www.postgresql.org/docs/current/wal-intro.html)
- [PostgreSQL logical replication](https://www.postgresql.org/docs/current/logical-replication.html)
- [IBM Sarama](https://github.com/IBM/sarama)

## In-app inbox boundary

The consumer diagram describes an external integration option. Workspace
notifications use [same-transaction inbox inserts](architecture.md#collaboration-transactions).
They do not depend on CDC, a running broker or a consumer. The existing
`user.created.v1` outbox and post-commit observer are unchanged.
