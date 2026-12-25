# Quality, verification and benchmarks

## Test strategy
Test-driven or small testable slices. Favor table-driven unit tests, isolated fixtures and explicit synchronization; keep wall-clock sleeps out of correctness assertions. Use injected clock/RNG for pure policies. For DB tests use real, isolated PostgreSQL (Compose/test container/CI service) and run migrations per fresh test schema/database; test production SQL. Use bounded deadlines while waiting on eventual conditions. No shared destructive test DB or hidden fallbacks.

## Required test matrix
| Area | Verification |
|---|---|
| Enqueue | defaults; invalid data/limits; persistence across process restart; due vs future |
| Idempotency | many concurrent same-key requests yield one ID/row; mismatched body returns conflict; omitted key creates distinct jobs; canonical defaults |
| Claim | many workers/jobs, no simultaneous current lease for a job; never claim future/terminal; deterministic priority ordering with a single claimant; queue filters |
| Ownership | new token each claim; renewal succeeds only while live; stale token/worker cannot finalize or renew; expired ownership cannot finish even before sweep |
| Attempt history | exactly one attempt row per committed claim; final state and attempt outcome atomic; no partial rows on rollback |
| Retry | correct budget boundaries including max_attempts=1; jitter range/cap/overflow; permanent failure; delayed retries not claimed early |
| Crash recovery | kill separate worker mid-job; lease expiry recovery; later attempt succeeds or dead-letters; competing sweeps are safe |
| Cancellation | pending, running, repeated, terminal; completion vs cancellation race; expiry after cancellation; stale cancellation ack |
| Worker pool | max active <= configured slots; no extra claims; handler errors/panics; no job busy spin; timeout; context cancellation; bounded shutdown; DB outage/backoff |
| API | auth, JSON/body limits, status/error mapping, filters, cursor, 404/405, result/history visibility, request timeouts |
| Replay | new ID, fresh attempts, original untouched; concurrent replay idempotency; reject non-dead-letter |
| Observability | readiness outage/drain; metrics parseable and bounded labels; logs redact credentials |
| Deploy | fresh Compose startup, migrations, multi-worker demo, persistent data, graceful drain |

For stale lease and recovery integration tests, prefer explicit test setup in DB to advance lease state or short lease durations with deadlines; do not shorten production defaults. For race tests, barriers/channels coordinate contention. Assert invariants using SQL and domain output. Concurrency load may reveal duplicate executions after expiry; distinguish legitimate new attempts from overlapping valid lease claims.

## CI
Use pinned Go and PostgreSQL service versions. On PR/push run gofmt check, go vet, go test ./..., go test -race ./..., integration tests with configured DB, build binaries, migration smoke test and generated-code drift check if applicable. Test Docker build separately if needed. Integration tests should have explicit command/tag and fail if required DB missing in CI; no silent pass from all tests skipped. Keep test commands documented; coverage is a signal, not a substitute for safety tests.

## Benchmark protocol
Use a fixed lightweight no-op handler plus one documented realistic I/O-bound workload (local fixed service, no external paid APIs). Measure enqueue p50/p95/p99, claim-to-start, queue wait, unique terminal completions/sec, attempts/sec, errors and retries, CPU/RSS/DB connections. Use wall clock for throughput and clearly define numerator/window. Report job count and confirm counts reconcile. Distinguish warm-up, enqueue-only and end-to-end. Run scenarios with 1/2/4/8 worker processes and 1/8/32 slots per worker as capacity allows; at least three repeat runs for key scenarios. Test up to 100k jobs if hardware/time permit, disclose smaller runs. Track DB pool and connection budget; avoid saturating test machine blindly.

Capture hardware, OS, Go/PG versions, DB config, worker count, concurrency, payload size, workload, duration, dataset size, scripts/commands, and raw data. Report median and variation. Include a worker crash recovery drill with recovery latency; do not benchmark by disabling durability. Use pprof and EXPLAIN ANALYZE only with controlled test data. Add before/after results only for measured optimizations.

Aspirational numbers such as 1,000 lightweight jobs/s and enqueue p95 under 20ms are hypotheses, not release promises. Publish actual results in benchmarks/README.md; no invented numbers. Document bottlenecks and next optimization. No resume performance claim unsupported by logs/results.
