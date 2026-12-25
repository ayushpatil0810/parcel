# Tests and benchmarks

[The CI workflow](../.github/workflows/ci.yml) runs on pushes and pull requests. Its `verify` job reads the Go version from `go.mod` and starts a fresh PostgreSQL service.

1. The formatting step lists Go files that need `gofmt`. A nonempty list fails the step.
2. Vet, unit tests, race tests, and the build run as separate steps. A failed command fails the job.
3. The migration step runs `cmd/migrate` twice. The first run must apply at least one version. The repeat must report zero.

```sh
go test -race ./...
```

The race detector instruments memory accesses during tests and reports unsynchronized reads and writes. It complements the migration smoke check, which uses a real database and asserts that schema changes and version tracking survive a second command invocation.

Run `go test ./...` for the unit checks. Follow the [local database setup](../README.md#local-database) to exercise the migration steps against a local PostgreSQL instance.
