# Parcel — distributed job queue

Parcel is a durable, PostgreSQL-backed job execution service written in Go. It accepts jobs over HTTP and processes them with independently deployable, horizontally scalable workers. Its design prioritizes correctness, bounded concurrency, observability, and predictable recovery from failures.

- Named queues, scheduled execution, priorities, and submission idempotency.
- Fixed worker slots, atomic claims, renewable leases, and durable attempt history.
- Delayed retries, dead-letter replay, cooperative cancellation, and crash recovery.
- Job, attempt, queue, and worker inspection through the authenticated [HTTP API](docs/openapi.yaml).
- Schema-aware readiness, structured logs, and private Prometheus metrics.

```mermaid
flowchart LR
  Producer -->|Submit and inspect| API
  API <-->|Durable job state| PostgreSQL
  Worker <-->|Claim, renew, recover, finalize| PostgreSQL
  Worker -->|Execute| Handler[Trusted Go handler]
```

## Quick start

Run from a fresh checkout with Docker Compose.

```sh
docker compose up -d --build --wait
```

Compose starts PostgreSQL, applies migrations, then starts a healthy API and worker. The API listens on `127.0.0.1:8080`. Submit a local job using the development bearer token.

```sh
curl -i -H 'Authorization: Bearer parcel_local_api_token' \
  -H 'Content-Type: application/json' \
  -d '{"type":"noop","payload":{},"idempotency_key":"quick-start-1"}' \
  http://127.0.0.1:8080/api/v1/jobs
```

Use the returned `Location` with the same bearer header to inspect the result. Run `docker compose up -d --scale worker=2` to add a worker and `docker compose down` to stop the stack and retain its data. Change `PARCEL_HTTP_PORT`, `PARCEL_METRICS_PORT`, or `PARCEL_DB_PORT` if a host port is already in use.

If you already have a deployment under the former TaskForge name, follow the [Parcel upgrade instructions](docs/06-operations.md#upgrading-to-parcel) to reuse its database and job history.

## Development

Use Go 1.27.4 from the repository root. Docker Compose is needed for the local PostgreSQL setup.

```sh
go build ./...
go test ./...
go vet ./...
go test -race ./...
```

Race tests require cgo and a supported C compiler. See [implementation progress](progress.md) for verified features and [walkthroughs](learning/README.md) for how the code works.

[CI](.github/workflows/ci.yml) runs these checks, checks Go formatting, and verifies first-run and repeat migrations against a fresh PostgreSQL service.

GNU Make with a POSIX shell provides `build`, `fmt`, `fmt-check`, `test`, `test-race`, `test-integration`, `migrate`, `up`, `down`, and `bench` targets.

## Operating limits

- Parcel runs at-least-once attempts within a finite budget. Handlers that write to external systems need their own idempotency.
- PostgreSQL is the coordination point and a failure domain.
- Cancellation depends on handler cooperation. Strict priorities can starve lower-priority jobs.
- Jobs and history persist until an operator applies an explicit retention policy.

See the [deployment and recovery runbook](docs/06-operations.md) and [benchmark report](benchmarks/README.md) for commands and verification evidence.

### Local database

Compose runs PostgreSQL 17.12 with a named data volume and a loopback-only port. The connection details below are local development fixtures. The migration command uses pgx v5.14.0 and Goose v3.30.2.

```sh
docker compose up -d --wait postgres
export DATABASE_URL='postgres://parcel:parcel_local@127.0.0.1:5432/parcel?sslmode=disable'
go run ./cmd/migrate
```

In PowerShell, set the environment variable with `$env:DATABASE_URL = 'postgres://parcel:parcel_local@127.0.0.1:5432/parcel?sslmode=disable'`. See [.env.example](.env.example) for optional settings. The Go command reads the process environment.

Run migrations explicitly before starting the service. The command applies pending versions and reports how many it ran. You can rerun it to check that the database is current. Use `docker compose down` to stop the database and retain its volume.

### Local worker

Start PostgreSQL, run migrations, and set `DATABASE_URL` as above. Run the worker in its own terminal.

```sh
go run ./cmd/worker
```

In another terminal, seed a local-only fixture and inspect its status.

```sh
docker compose exec -T postgres psql -U parcel -d parcel -c "INSERT INTO parcel.jobs (type, payload) VALUES ('noop', '{}') RETURNING id;"
docker compose exec -T postgres psql -U parcel -d parcel -c "SELECT id, status, attempts, result FROM parcel.jobs WHERE type = 'noop' ORDER BY created_at DESC LIMIT 5;"
```

The trusted `noop` handler returns `{"ok": true}`. You can run another worker process against the same database. Set `WORKER_CONCURRENCY` and the comma-separated `WORKER_QUEUES` per process. The [environment example](.env.example) includes polling, lease, and shutdown defaults.

### Local HTTP API

Run migrations first. With `DATABASE_URL` set, start the API in loopback development mode.

```sh
DEV_INSECURE=true go run ./cmd/server
```

In PowerShell, set `$env:DEV_INSECURE = 'true'` before `go run ./cmd/server`. For a bearer-authenticated deployment, set `API_TOKEN` and leave `DEV_INSECURE` false. Protect traffic with a TLS reverse proxy and keep operational endpoints on a private network.

```sh
curl -i -H 'Content-Type: application/json' \
  -d '{"type":"noop","payload":{},"idempotency_key":"local-noop-1"}' \
  http://127.0.0.1:8080/api/v1/jobs
curl "http://127.0.0.1:8080/api/v1/jobs/$JOB_ID"
```

Set `JOB_ID` to the returned job ID. Bearer-authenticated requests also include `Authorization: Bearer $API_TOKEN`. See the [OpenAPI contract](docs/openapi.yaml) for routes, filters, and response schemas.

Run an API and worker, then submit a report with a producer example. The TypeScript example uses Node.js 24. Each command takes an idempotency key and reads `PARCEL_URL` and `API_TOKEN` from the environment.

```sh
go run ./examples local-report-go
node examples/submit.ts local-report-ts
python examples/submit.py local-report-py
```

Use the same key when repeating a request after a transient failure. The examples report an idempotency conflict if the key belongs to different input. Inspect the new job to see the report result `{"report_id":"sample","count":3,"total":16}`.

The API and worker have private operations listeners at `127.0.0.1:9090` and `127.0.0.1:9091` by default. Set `METRICS_ADDR` to a distinct address for additional local processes. `/healthz` checks the process, `/readyz` checks compatible migrations and database availability, and `/metrics` exposes Prometheus data. Readiness drops during drain.

### PostgreSQL integration tests

Use a dedicated PostgreSQL test instance with a `CREATEDB` role. The tests create and remove individually named databases on that instance and fail if their database URL is missing.

```sh
PARCEL_TEST_DATABASE_URL="$DATABASE_URL" go test -count=1 -tags=integration ./...
```

In PowerShell, set `$env:PARCEL_TEST_DATABASE_URL = $env:DATABASE_URL` before running the Go command. Add `-race` when a supported C compiler is available.

## Specification map
- [AGENTS.md](AGENTS.md): mandatory agent workflow, quality standards, Git rules.
- [Product scope](docs/01-product.md): goals, scope, feature tiers.
- [Architecture](docs/02-architecture.md): components, data flow, repository layout.
- [Persistence](docs/03-storage.md): schema, transactions, leases, invariants.
- [Execution](docs/04-execution.md): worker pool, retries, cancellation, shutdown.
- [HTTP API](docs/05-api.md): endpoints, contracts, validation and access control.
- [Operations](docs/06-operations.md): configuration, logs, metrics, deployment.
- [Verification](docs/07-testing.md): tests, race checks, failure scenarios, benchmarks.
- [Implementation plan](docs/08-roadmap.md): ordered deliverables and acceptance gates.
- [Decision records](docs/09-decisions.md): explicit choices and trade-offs.
- [Progress tracker](progress.md): initial status and update format.
