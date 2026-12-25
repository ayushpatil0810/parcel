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
