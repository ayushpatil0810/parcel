# Metrics and operations

[observability.HealthRoutes](../internal/observability/http.go) serves process liveness and readiness on a private listener. [Store.CheckSchema](../internal/storage/postgres/connect.go) reads the applied migration version within the database query timeout.

1. Liveness returns HTTP 200 while the process can answer.
2. Readiness checks the database migration version and fails during drain.
3. [Worker.Ready](../internal/worker/worker.go) becomes true after the first heartbeat and false when draining starts.
4. [Server.ServeHTTP](../internal/api/server.go) logs the route template, status, duration, and request ID. It leaves request bodies, raw URLs, and credentials out of those events.

```go
return store.CheckSchema(requestCtx, migrations.SchemaVersion)
```

The version query serves as a bounded connectivity check. It also detects stale schemas that would reject ordinary database operations. When no database is reachable or the schema version differs, the process can remain live while readiness responds with HTTP 503.

Run `go test ./internal/api -run TestHTTPLogs` to check request log redaction. With the [integration database](../README.md#postgresql-integration-tests), run `go test -count=1 -tags=integration ./internal/storage/postgres -run TestCheckSchema`.

## Scraping metrics

[observability.Metrics](../internal/observability/metrics.go) exposes a separate Prometheus registry for each process. API route labels come from registered patterns. Worker labels describe fixed attempt outcomes. [Store.Backlog](../internal/storage/postgres/backlog.go) loads status counts and oldest due age for a designated API replica. The refresh loop updates the cached gauges every 15 seconds, while scrapes read the registry directly.

Parcel metrics use the `parcel_` prefix. For example, `rate(parcel_job_attempts_total[5m])` shows the per-second rate of recorded attempt outcomes.

Run `go test ./internal/observability -run TestMetrics` to check sample values, labels, and the private scrape handler.

## Starting the container stack

[compose.yaml](../compose.yaml) waits for PostgreSQL health and a successful migration task before starting the API and worker. The same [Dockerfile](../Dockerfile) builds their Go executables and the [loopback probe](../cmd/healthcheck/main.go). Health checks use the private readiness listeners. A failed migration leaves its service in a failed state, which keeps dependent services from starting.

Run `docker compose up -d --build --wait` and inspect the migration exit code, API health, and worker health with `docker compose ps -a`. The [quick start](../README.md#quick-start) shows how to exercise the API and scale workers.

The default Compose project name is `parcel`. To keep an older project's PostgreSQL volume, reuse its project name and connection settings when following the [upgrade instructions](../docs/06-operations.md#upgrading-to-parcel).
