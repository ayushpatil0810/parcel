# Tests and benchmarks

[The CI workflow](../.github/workflows/ci.yml) runs on pushes and pull requests. Its `verify` job reads the Go version from `go.mod` and starts a fresh PostgreSQL service.

1. The formatting step lists Go files that need `gofmt`. A nonempty list fails the step.
2. Vet, unit tests, race tests, and the build run as separate steps. A failed command fails the job.
3. The migration step runs `cmd/migrate` twice. The first run must apply at least one version. The repeat must report zero.
4. The integration suite creates a database per test through [testpostgres.New](../internal/testpostgres/database.go). It applies embedded migrations before handing the test its pool. Cleanups close the pool before dropping the generated database.

```sh
go test -race ./...
```

The race detector instruments memory accesses during tests and reports unsynchronized reads and writes. It complements the migration smoke check, which uses a real database and asserts that schema changes and version tracking survive a second command invocation.

Run `go test ./...` for the unit checks. Follow the [PostgreSQL integration setup](../README.md#postgresql-integration-tests) and run `go test -race -count=1 -tags=integration ./...` to exercise real SQL and its constraints. The integration build tag excludes database fixtures from the ordinary unit suite. An explicitly requested integration run fails when its database URL is absent.

## Deployment checks

[scripts/compose_smoke.py](../scripts/compose_smoke.py) creates an isolated Compose project with two workers. It drives the public API while stopping and replacing service processes. Checks poll bounded conditions, such as a job becoming running before its worker is killed. The script checks that the replacement's attempt follows the expired one and that a graceful stop finishes a job in its original attempt.

Run `python scripts/compose_smoke.py`. CI runs the script in its separate Compose job and validates OpenAPI in the Go verification job.

The fresh-clone run is recorded in [progress.md](../progress.md). It verified the full script from committed sources with a new Compose database and left the checkout clean.

## Measuring execution

The fixed-source [report handler](../cmd/worker/report_source.go) can run a network-bound job against a configured loopback fixture. It uses the job context for its GET request and bounds the response. [The metrics registry](../internal/observability/metrics.go) exposes CPU and memory counters where supported and records the interval from a returned claim to handler dispatch. The deployment drill also times the interval from issuing the worker kill to observing the recovered job succeed.

Run `go test ./cmd/worker -run TestConfiguredReportSource` to verify the fixed-source handler.

[benchmarks/run.py](../benchmarks/run.py) starts independent API and worker processes for each trial against a fresh database. It measures submission wall time at the producer and records when all submitted jobs reach terminal states. It then reconciles job and attempt counts in PostgreSQL and samples the private process metrics. Run `python benchmarks/run.py --jobs 100 --repeat 1 --scenarios 1x1` for a short trial.

The [benchmark report](../benchmarks/README.md) records the 36-trial matrix, sustained 100,000-job run, and fixed I/O backlog experiment. [benchmarks/claim_plan.sql](../benchmarks/claim_plan.sql) measures the claim candidate query inside a transaction that rolls back its fixture rows.
