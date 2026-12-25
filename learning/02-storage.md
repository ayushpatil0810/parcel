# Persistence and migrations

The local database in [compose.yaml](../compose.yaml) stores data in a named volume. The versioned SQL files in [migrations/](../migrations) create the `taskforge` schema, jobs, and attempt history.

1. [cmd/migrate/main.go](../cmd/migrate/main.go) reads the database settings, opens a pgx-backed connection pool, and verifies connectivity with a bounded ping.
2. [migrations/migrations.go](../migrations/migrations.go) gives Goose embedded SQL and a PostgreSQL advisory lock. The lock lets one migration process change a database at a time.
3. Goose applies pending SQL versions transactionally and tracks them in `public.goose_db_version`. Qualifying the table keeps version tracking stable even when creating a schema named after the connecting role changes its search path. The command reports the number applied.

```go
//go:embed *.sql
var files embed.FS
```

Embedding packages the SQL inside the migration executable at build time. The runner can locate migrations independently of its current working directory. A bad connection, interrupted run, or migration failure exits with an error. Connection errors omit the connection string.

PostgreSQL `CHECK` constraints reject impossible row states, including partial running ownership and terminal jobs without a completion timestamp. The unique partial index on `job_attempts` includes only running attempts and allows at most one per job.

Set up [PostgreSQL integration tests](../README.md#postgresql-integration-tests), then run `go test -count=1 -tags=integration ./migrations`. The tests reject invalid states, roll the schema back, and reapply the same migrations in isolated databases.
