# Architecture decision records

Status: accepted defaults for implementation; append new ADRs with date, context, options, outcome and consequences. If a later choice changes a guarantee or public contract, record the replacement ADR and update dependent specs/tests together.

## ADR-001 — PostgreSQL as sole coordinator
Choose PostgreSQL durable rows, indexes and short transactions with SKIP LOCKED rather than Redis or an in-memory queue. Simplifies state/attempt/idempotency atomicity and ops. Trade-off: polling/DB contention, single DB failure domain; measure with real workload.

## ADR-002 — At-least-once attempts with fenced leases
Choose expiring per-attempt ownership tokens, renewals and recovery. No exactly-once promise. Stale attempts cannot modify queue state but external effects require idempotency. Finite retry budgets can be exhausted by repeated crashes.

## ADR-003 — Fixed worker slots and direct DB claims
Independent Go processes, one claim per free slot, no unbounded prefetch. No dedicated scheduler or broker in v1; due time in DB. More replicas need DB capacity; strict priority can starve low-priority work.

## ADR-004 — HTTP producers, trusted Go handlers
SDKs submit and inspect via JSON HTTP; trusted registered Go handlers execute compiled code. No arbitrary remote code execution or Python/TS worker protocol. Simpler deployment/contract; polyglot worker protocol is a separate design.

## ADR-005 — Terminal history and new-job replay
Represent retry as pending with due time; store attempt history; dead-letter terminal state; replay creates a fresh linked row. Preserves audit trail, uses more storage; retention policy remains explicit.

## ADR-006 — Cooperative cancellation
Cancellation persists a request, handler context is cancelled, terminal result fenced. It cannot undo side effects or forcibly kill a goroutine. Process hard-exit and lease expiry provide state recovery for non-cooperative handlers.

## ADR-007 — Single trusted deployment scope
Bearer authentication, private ops endpoints, no public multi-tenant guarantees. Keep token handling and input limits mandatory. Tenant-aware keys/authorization must be designed before multi-tenancy.

## ADR-008 — Reproducibility over dependency count
Use standard HTTP, pgx, optional sqlc, versioned migrations, Compose and CI. Select concrete versions from actual environment. Avoid adding Redis/Kafka/Kubernetes solely for technology breadth.

## ADR-009 — Parcel project name and schema upgrade

2026-12-25. Use Parcel in user-facing material and `parcel` for the Go module, Compose defaults, and PostgreSQL schema. Keep the previous versioned migrations and rename the schema in place with migration 6. This preserves existing databases and gives new deployments the same schema. Existing Compose installations can retain their project name and volume. Project-prefixed environment variables and metrics move to `PARCEL_` and `parcel_`.
