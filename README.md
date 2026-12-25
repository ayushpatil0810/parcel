# TaskForge — distributed job queue

TaskForge is a durable, PostgreSQL-backed job execution service written in Go. It accepts jobs over HTTP and processes them with independently deployable, horizontally scalable workers. Its design prioritizes correctness, bounded concurrency, observability, and predictable recovery from failures.

## Development

The current implementation starts with the Go module and database configuration. Use Go 1.27.4 from the repository root.

```sh
go build ./...
go test ./...
go vet ./...
go test -race ./...
```

Race tests require cgo and a supported C compiler. See [implementation progress](progress.md) for verified features and [walkthroughs](learning/README.md) for how the code works.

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

The name TaskForge is provisional. Keep it consistent unless the repository owner selects another name.
