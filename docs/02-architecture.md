# Architecture and boundaries

## System overview
```mermaid
flowchart LR
  C[Producer HTTP clients] --> A[HTTP API]
  A --> P[(PostgreSQL)]
  W1[Worker process A] <-->|Claim, renew, finalize| P
  W2[Worker process B] <-->|Claim, renew, finalize| P
  W1 --> H1[Bounded handler pool]
  W2 --> H2[Bounded handler pool]
  R[Recovery loop in workers] --> P
  A --> M[Metrics scraper]
  W1 --> M
  W2 --> M
```

A producer submits a registered job type and JSON payload. API validates and inserts a durable row; workers claim due jobs directly from PostgreSQL using short transactions. Workers execute trusted handlers outside transactions. Successful, failed, retry and cancellation transitions are fenced by the current lease. Every worker can run bounded recovery sweeps; locking prevents sweep collisions. No leader election and no separate scheduler service are needed for v1; scheduled jobs are ordinary rows with a future run_at.

## Components
- API process: HTTP transport, validation, authentication, job service calls, readiness and metrics. No handler execution.
- Queue domain: states, job metadata, transition/error contracts and retry policy.
- PostgreSQL adapter: migrations/queries, atomic operations, durability, idempotency and recovery.
- Worker process: fixed concurrency slots, claim loop, lease heartbeat, handler registry, cancellation, shutdown and liveness.
- Observability: low-cardinality metrics, structured logs, health/readiness. No sensitive payload values.
- Example application: trusted handlers with clear side-effect/idempotency examples.

## Suggested eventual repository tree
```text
cmd/server/        # composition root
cmd/worker/        # composition root and registered handlers
cmd/migrate/       # optional explicit migration command
internal/api/      # HTTP handlers, middleware, DTOs
internal/queue/    # domain types and service contracts
internal/storage/postgres/ # pgx/sqlc queries and adapter
internal/worker/   # worker execution, registry, heartbeat
internal/retry/    # pure retry policy
internal/config/   # validated settings
internal/observability/ # metrics and logging
migrations/        # ordered versioned migrations
examples/          # producer and handler examples
sdk/               # optional thin clients
benchmarks/        # reproducible workload and report
tests/             # cross-component integration, if needed
docs/              # product specifications and ADRs
learning/          # implementation walkthroughs
.github/workflows/
Dockerfile
compose.yaml
Makefile
go.mod
progress.md
```

Introduce packages only as needed. Unit tests live alongside their Go packages. Do not introduce a shared utils package as a dumping ground.

## Dependency direction
API and worker consume small queue/store interfaces defined at the use site. PostgreSQL implements those contracts and owns SQL mapping. Pure domain/retry logic must not import HTTP or database drivers. main packages wire config, pool, metrics and handlers; pass dependencies rather than using globals. Use pgx and optionally sqlc; if sqlc is selected, commit config, query sources and deterministic generated code, and check generated drift in CI.

## Interaction timeline
1. API accepts job -> commits INSERT -> returns job ID.
2. Idle worker capacity triggers claim -> commits running status, token and attempt increment.
3. Handler receives context and immutable job input. Renewal keeps lease current.
4. Handler finishes -> conditional state transition and attempt outcome commit together.
5. Crash or lost lease -> recovery expires ownership, then schedules retry or dead-letters.
6. A new attempt has a different token; the old process cannot finalize the job.
