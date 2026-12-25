# Operations, deployment and observability

## Configuration
Use environment variables parsed into typed structs; validate before starting. Document defaults in .env.example (dummy/local values only). Avoid leaking DATABASE_URL or API_TOKEN in errors/logs.

| Variable | Suggested local default / behavior |
|---|---|
| DATABASE_URL | required, local Compose example |
| HTTP_ADDR | 127.0.0.1:8080 (container override) |
| API_TOKEN | required except explicit dev mode |
| DEV_INSECURE | false |
| METRICS_ADDR | 127.0.0.1:9090 for API and 127.0.0.1:9091 for worker (private network override) |
| WORKER_QUEUES | default |
| WORKER_CONCURRENCY | 8 |
| DB_MAX_CONNS | 16 per process, tune to DB capacity |
| DB_QUERY_TIMEOUT | 3s |
| LEASE_TTL | 30s |
| LEASE_RENEW_INTERVAL | 10s |
| POLL_INTERVAL | 250ms |
| RECOVERY_INTERVAL | 5s |
| WORKER_HEARTBEAT_INTERVAL | 10s |
| WORKER_STALE_AFTER | 30s |
| RETRY_BASE / RETRY_CAP | 1s / 5m |
| SHUTDOWN_GRACE / SHUTDOWN_CLEANUP | 30s / 5s |
| LOG_LEVEL | info |
| METRICS_DB_AGGREGATES | true on the designated API process |

Choose concrete dependency versions supported in the environment; pin them in go.mod, go.sum, Docker images and CI. Document exact tooling and migration command in README. Do not assume all developers have extra generators installed.

## Development/deployment
- Multi-stage Docker build, minimal non-root runtime, explicit server/worker commands.
- Compose: PostgreSQL with named volume and healthcheck; one migration job before starting server/workers; API service, scalable worker service, optional Prometheus/Grafana profile. Configure private networking and avoid fixed container_name for workers. Only bind API to loopback on host for local usage. Use a separate container-private metrics listener.
- Provide reproducible Makefile targets: build, fmt/check, test, test-race, test-integration, migrate, up/down, bench. Document how to run locally without Docker if feasible.
- Pin database version and migration tool; include upgrade/backup notes. Do not reset volumes for routine runs. Document explicit destructive local reset separately.
- One-command demo: start DB/migration/API/workers; submit deterministic example; inspect result; scale workers via Compose; induce failure/retry; kill a worker, recover and inspect attempts. Document actual commands/output after testing.

### Container setup

Run `docker compose up -d --build --wait`. The local image uses the pinned Go 1.27.4 builder and runs static binaries as UID and GID 65532. PostgreSQL must become healthy before the migration job runs. API and worker health checks require that the migration job has succeeded. Both use the loopback probe in `cmd/healthcheck`.

The published API, API metrics, and database ports bind to the host loopback interface. Workers expose their operations listener inside the Compose network. To scale worker containers, run `docker compose up -d --scale worker=2`. The worker stop grace period is 45 seconds. Allow a longer external stop window if overriding the worker's shutdown timings.

The Compose credentials are development fixtures. For a deployment, configure managed secrets, restrict database and operations access, and put the API behind a TLS reverse proxy. Back up PostgreSQL with a compatible `pg_dump` before schema or version upgrades. Test the restore into a separate instance, then run the migration job before rolling out new API and worker binaries. The named volume survives `docker compose down`.

### Upgrading to Parcel

Stop the existing API and let workers drain before upgrading. Back up the database as described above. Migration 6 renames the schema to `parcel` and carries forward the existing jobs, attempts, workers, indexes, and migration history. For a deployment outside Compose, use the existing `DATABASE_URL` when running the Parcel migration binary, then start the Parcel API and workers.

Compose names its default volume after the project. To reuse an existing volume, pass the original project name with `-p` and configure the existing database credentials. For the former default local project, put the following development fixture values in `.env.parcel-upgrade`. If the local clients still use the former fixture token, include the `PARCEL_API_TOKEN` line as well.

```dotenv
PARCEL_POSTGRES_DB=taskforge
PARCEL_POSTGRES_USER=taskforge
PARCEL_POSTGRES_PASSWORD=taskforge_local
PARCEL_DATABASE_URL=postgres://taskforge:taskforge_local@postgres:5432/taskforge?sslmode=disable
PARCEL_API_TOKEN=taskforge_local_api_token
```

```sh
docker compose -p taskforge --env-file .env.parcel-upgrade stop server worker
# Back up the existing database before applying the migration.
docker compose -p taskforge --env-file .env.parcel-upgrade up -d --build --wait
```

Use the same project name and environment file for subsequent Compose commands. Move project-prefixed environment overrides to `PARCEL_` and update Prometheus rules and dashboards to use `parcel_` metrics.

### Failure drills

Run `python scripts/compose_smoke.py` from a checkout with Docker Compose. The script creates a uniquely named Compose project and cleans up its disposable volume. It verifies two workers sharing jobs, timeout retries and dead-letter, expiry after killing a running worker, graceful drain, PostgreSQL outage readiness, persisted results after restart, and private metrics. The optional `delay_ms` field on `generate_report` is limited to ten seconds and lets the drill observe in-flight work.

The fresh-clone drill completed 12 jobs on two worker processes with one succeeded attempt each. The timeout job recorded `retry` then `dead_letter`. The killed worker's job recorded `lease_expired` then `succeeded` under a new worker ID. A normal stop drained the running job in one attempt. A database outage returned API readiness and enqueue HTTP 503 while liveness stayed HTTP 200. The completed job remained readable after restart.

## Health and logging
Liveness indicates process running; readiness fails when DB unavailable, migrations incompatible, or draining. Use bounded DB checks. Worker readiness/liveness should reflect loop startup and draining; no dependence on instantaneous queue depth. Structured slog events: request accepted, job claimed, completed, failed, retry scheduled, lost lease, recovered, cancellation, shutdown. Log job id/type/queue, attempt, worker id, duration and correlation id where useful. Redact payload, token, credential and user-sensitive error text. No stack dumps containing secrets in API responses.

## Metrics
Use Prometheus naming conventions and units. Expose on private ops listener, not unauthenticated public API. Suggested metrics:
- parcel_jobs_enqueued_total, parcel_job_attempts_total{outcome}, parcel_jobs_recovered_total, parcel_lease_lost_total
- parcel_job_execution_duration_seconds (histogram), parcel_job_queue_wait_seconds (histogram), parcel_http_request_duration_seconds{route,method,status_class}
- parcel_worker_active_jobs and capacity gauges per scrape target
- parcel_queue_jobs{status} and parcel_oldest_due_job_age_seconds from bounded periodic aggregate queries (single designated API scrape or dedupe identical DB-backed gauges across replicas)
- DB errors and poll errors counters; worker/DB connection stats if practical.
Never use job UUID, arbitrary queue/type, token or raw URL as metric labels. Only allow bounded configured queue/type labels if explicitly justified. Distinguish attempt count from unique jobs. Document histogram buckets and dashboard queries. Avoid querying large tables directly on every scrape; cache aggregates with refresh age and errors.

Scrape the private `/metrics` listeners. The API labels request durations with registered route templates, `GET`, `POST`, or `OTHER`, and HTTP status class. Worker attempt outcomes and queue states use the fixed state enumerations. Histograms report seconds. Attempt and queue wait buckets run from 1 ms to 60 s. HTTP request buckets run from 1 ms to 15 s.

Keep `METRICS_DB_AGGREGATES=true` on one API replica. Database aggregates refresh every 15 seconds. Inspect `time() - parcel_queue_refresh_timestamp_seconds` for snapshot age. To track processing separately from backlog, use `rate(parcel_job_attempts_total[5m])` and `parcel_oldest_due_job_age_seconds`.

## Operational runbook
Backlog: compare due pending age, worker utilization, DB pool and retry metrics; scale workers only if DB has capacity. Crash: leases expire then sweep recovers; inspect attempt history. Dead-letter: inspect safely, resolve root cause, replay with new job ID/idempotency key. DB outage: readiness 503, stop accepting work, workers back off; after recovery verify pending/recovery counts. Never manually edit lease rows while workers run without a documented repair procedure. Graceful deploy: stop claims, drain, respect orchestrator timeout > shutdown bounds. For malicious/untrusted traffic, require TLS, authentication, private network and external rate limit; review threat model before public hosting.
