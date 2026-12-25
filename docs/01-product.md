# Product requirements

## Objective
Provide a reliable service for asynchronous execution of bounded jobs such as report generation, notifications and webhook delivery. Producers submit named job types and structured payloads. Independent Go workers register trusted handlers and execute available jobs with persistent status tracking.

## Personas
- Application developer: submit a job, obtain an ID, inspect status, safely retry requests.
- Worker developer: register typed or validated handlers and control concurrency/timeouts.
- Operator: see queue backlog, failures, retries and worker liveness; recover jobs without losing durable state.

## Required release scope
- Durable PostgreSQL queue, named queues, scheduling, priorities, job status, attempt history and results/errors.
- Multiple independent worker processes; configurable bounded concurrency, atomic claim, leased ownership with heartbeat, crash recovery and stale-writer fencing.
- At-least-once processing subject to bounded retry policy; delayed retries with exponential backoff and jitter; dead-letter state and explicit replay; cooperative cancellation.
- HTTP API for enqueue, inspect, filter, cancel, replay, queue and worker information; scoped submission idempotency; validation and bounded inputs.
- Health/readiness, structured logs, Prometheus metrics, Docker Compose, CI, deterministic tests, real PostgreSQL integration and documented performance measurements.
- Go handler registry and example worker. JSON HTTP clients from TypeScript/Python can submit and inspect jobs; remote execution of arbitrary code is not supported.

## Follow-on scope (only after core gates pass)
- Go, TypeScript and Python producer SDK conveniences (thin HTTP clients with typed errors, timeouts, examples).
- Optional original Next.js operations dashboard backed by the API; no direct DB access.
- Optional Redis adapter, queue-level distributed concurrency quotas, optional weighted fairness, OpenTelemetry traces. Each needs a separate design and tests; do not claim these features before implementing them.

## Non-goals
Exactly-once external side effects, arbitrary shell jobs, distributed code execution, DAG workflows, Kafka, Kubernetes, multi-region replication, automatic DB failover, multi-tenant SaaS billing, or replacing PostgreSQL. A single database is the coordination point and a failure domain; independent workers do not make storage highly available.

## Scope and correctness priorities
Correctness and recovery > operational clarity > measured performance > cosmetic polish. Priorities are strict within a worker's eligible queue set in the initial release; sustained high-priority traffic may starve lower-priority work. No FIFO guarantee for completion with concurrent workers. Jobs are retained until explicitly pruned; retention/archival is a later configurable operational task. Never purge jobs automatically without a documented policy.
