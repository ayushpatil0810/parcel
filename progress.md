# Implementation progress

Status: In progress.

Current milestone: M5 — Operations and verification.
Next action: make the scale, retry, crash recovery, drain, and database outage drills reproducible and verify the full workflow from a fresh clone.
Last verified: 2026-12-25.

## Milestones
- [x] M0 — Repository foundation
- [x] M1 — Durable queue
- [x] M2 — Worker runtime
- [x] M3 — Reliability
- [x] M4 — HTTP interface
- [ ] M5 — Operations and verification
- [ ] M6 — Performance and release evidence
- [ ] M7 — Optional enhancements (deferred; not part of core release gate)

## Completed slices
- M0 / Go module and database configuration. The module pins Go 1.27.4. `internal/config.LoadDatabase` validates the connection setting, pool limit, and query timeout. Walkthrough in [learning/01-foundation.md](learning/01-foundation.md). Commit subject `chore(repo): scaffold Go module and database configuration`.
- M0 / PostgreSQL and migrations. Added loopback-only PostgreSQL 17.12, an explicit `cmd/migrate` command, and the initial `taskforge` schema. Walkthrough in [learning/02-storage.md](learning/02-storage.md). Commit subject `feat(storage): add local PostgreSQL and migration runner`.
- M0 / Baseline CI. Added pinned GitHub Actions with formatting, vet, tests, race, build, and PostgreSQL migration smoke checks. Walkthrough in [learning/11-testing.md](learning/11-testing.md). Commit subject `ci(repo): verify Go and PostgreSQL migrations`.
- M1 / Queue schema and domain. Added job and attempt types, versioned tables, state constraints, and claim, expiry, list, and idempotency indexes. Tagged CI tests use separate databases created by `internal/testpostgres`. Walkthroughs in [learning/02-storage.md](learning/02-storage.md) and [learning/11-testing.md](learning/11-testing.md). Commit subject `feat(storage): define jobs and attempt history schema`.
- M1 / Enqueue and job reads. Added validated submission defaults, SHA-256 fingerprints, scoped idempotency, job detail and filtered keyset pages. Walkthrough in [learning/02-storage.md](learning/02-storage.md). Commit subject `feat(storage): enqueue and read durable jobs`.
- M1 / Atomic claim. Added due-time and queue filtering, priority ordering, fresh attempt leases, and atomic attempt inserts. Walkthrough in [learning/03-atomic-claim.md](learning/03-atomic-claim.md). Commit subject `feat(storage): claim due jobs with fenced leases`.
- M1 / Fenced completion. A live worker and token can complete or dead-letter a job. Job and attempt completion share a transaction. Walkthrough in [learning/03-atomic-claim.md](learning/03-atomic-claim.md#finishing-under-a-lease). Commit subject `feat(storage): finalize jobs with lease fencing`.
- M2 / Worker slots and shutdown. Added a registry, fixed claim loops, handler deadlines, panic recovery, bounded polling, graceful drain, and hard cleanup timeout. Walkthroughs in [learning/04-worker-pool.md](learning/04-worker-pool.md) and [learning/09-shutdown.md](learning/09-shutdown.md). Commit subject `feat(worker): run fixed execution slots with bounded shutdown`.
- M2 / Runnable worker. `cmd/worker` wires environment settings, a bounded pool, a fresh worker ID, a trusted `noop` handler, structured logs, and process signals. The README includes the local demonstration. Commit subject `feat(worker): add runnable PostgreSQL worker command`.
- M3 / Lease renewal. Renewals are fenced using PostgreSQL time after locking. Workers retry transient renewal errors within a conservative elapsed-time deadline and cancel handlers on lost ownership or persisted cancellation requests. Walkthrough in [learning/05-leases-recovery.md](learning/05-leases-recovery.md). Commit subject `feat(worker): renew and monitor running leases`.
- M3 / Retry policy and dead-letter. Added capped equal jitter, worker error classification, delayed retries, and database-enforced attempt budgets. Walkthrough in [learning/06-retries.md](learning/06-retries.md). Commit subject `feat(worker): schedule bounded retries and terminal failures`.
- M3 / Crash recovery. Every worker sweeps bounded batches of expired leases. The store uses row locking to recover each attempt once and closes its history atomically with retry, dead-letter, or cancellation. Walkthrough in [learning/05-leases-recovery.md](learning/05-leases-recovery.md#recovering-an-expired-attempt). Commit subject `feat(worker): recover expired attempts with concurrent sweeps`.
- M3 / Worker liveness. Each process registers its queue selection and capacity before polling, updates a database-clock heartbeat, and stops reporting during drain. Walkthrough in [learning/05-leases-recovery.md](learning/05-leases-recovery.md#reporting-worker-liveness). Commit subject `feat(worker): persist process registration and heartbeats`.
- M3 / Cancellation. Added immediate pending cancellation and persisted running requests. Fenced finalization and expiry honor a committed request. Walkthrough in [learning/07-cancel-replay.md](learning/07-cancel-replay.md). Commit subject `feat(storage): persist cooperative job cancellation`.
- M3 / Replay. Dead-letter jobs can be replayed with a new identity, original lineage, and a fresh budget. Replay keys use their own uniqueness scope. Walkthrough in [learning/07-cancel-replay.md](learning/07-cancel-replay.md#replaying-a-dead-letter-job). Commit subject `feat(storage): replay dead-letter jobs idempotently`.
- M4 / HTTP submission and inspection. Added `cmd/server`, bounded HTTP and PostgreSQL operations, bearer auth, request IDs, enqueue, detail, liveness, readiness, and the OpenAPI contract for these routes. Walkthrough in [learning/08-api.md](learning/08-api.md). Commit subject `feat(api): add authenticated job submission and inspection`.
- M4 / HTTP cancellation and replay. Connected authenticated state changes to PostgreSQL and extended the OpenAPI contract. Walkthrough in [learning/07-cancel-replay.md](learning/07-cancel-replay.md). Commit subject `feat(api): expose cancellation and dead-letter replay`.
- M4 / Paged reads. Added job filters and keyset paging, attempt history, queue counts and ages, and worker liveness pages. Walkthrough in [learning/08-api.md](learning/08-api.md#reading-bounded-pages). Commit subject `feat(api): list jobs, attempts, queues, and workers`.
- M4 / End-to-end producer examples. Added the trusted report handler and Go, TypeScript, and Python clients. Walkthrough in [learning/08-api.md](learning/08-api.md#running-through-a-worker). Commit subject `feat(examples): submit and process reports end to end`.
- M5 / Readiness and logs. Added schema-aware readiness, per-process operations listeners, worker drain readiness, and structured request logs with redacted inputs. Walkthrough in [learning/10-observability.md](learning/10-observability.md). Commit subject `feat(ops): add private readiness and structured request logs`.
- M5 / Prometheus metrics. Added private scrape endpoints, fixed-label API and worker metrics, and designated API aggregate refreshes. Walkthrough in [learning/10-observability.md](learning/10-observability.md#scraping-metrics). Commit subject `feat(ops): expose bounded Prometheus metrics`.
- M5 / Container deployment. Added a pinned multi-stage image, loopback health probes, a migration-first Compose stack, and Makefile development targets. Walkthrough in [learning/10-observability.md](learning/10-observability.md#starting-the-container-stack). Commit subject `feat(ops): package the non-root Compose stack`.

## Verification log
- Go module and configuration. `gofmt`, `go test ./internal/config`, `go build ./...`, `go test ./...`, `go vet ./...`, and `go test -race ./...` passed. The race run used w64devkit GCC because the default MinGW GCC lacks 64-bit support.
- PostgreSQL and migrations. `docker compose config --quiet` and `docker compose up -d --wait --wait-timeout 60 postgres` passed. `SHOW server_version` returned 17.12 and `docker compose port postgres 5432` returned `127.0.0.1:5432`. Two concurrent migration binaries on a fresh database applied one version in total. `go run ./cmd/migrate` reapplied zero versions, the catalog showed schema `taskforge` at version 1, and malformed connection settings exited without leaking the test value. `go build ./...`, `go test ./...`, `go vet ./...`, and `go test -race ./...` passed.
- CI. `actionlint -no-color .github/workflows/ci.yml` passed with v1.7.12. Local equivalents of all workflow checks passed, including `gofmt -l .` with no output and the migration smoke check with `applied=1` then `applied=0`. Reviewed committed files and workflow configuration for secrets. Database connection values are disposable development and CI fixtures.
- Queue schema. `go test -count=1 -tags=integration ./migrations` verified database constraints and full rollback and reapplication on PostgreSQL 17.12. `go build ./...`, `go test ./...`, `go vet ./...`, `go test -race ./...`, `go test -race -count=1 -tags=integration ./...`, and actionlint passed.
- Enqueue and reads. `go test ./internal/queue` and `go test -count=1 -tags=integration ./internal/storage/postgres` passed. Twenty-four concurrent submissions with the same key produced one job. Tests verified canonical defaults, key conflicts, queue scope, unkeyed inserts, and stable ID tie-breaking in filtered pages. `go build ./...`, `go test ./...`, `go vet ./...`, `go test -race ./...`, and `go test -race -count=1 -tags=integration ./...` passed.
- Atomic claim. `go test -count=3 -tags=integration ./internal/storage/postgres -run TestClaim` passed. Eight concurrent claimants reserved 48 jobs with matching attempt rows each run. Future and terminal jobs stayed ineligible, and an injected attempt insert failure rolled back the job update. Build, vet, unit, race, and tagged PostgreSQL race checks passed.
- Fenced completion. `go test -count=3 -tags=integration ./internal/storage/postgres -run TestFinish` passed. The store rejected wrong workers, tokens, and expired ownership. Success and terminal failure closed their attempts, and an injected history update failure rolled back the job update. Build, vet, unit, race, and tagged PostgreSQL race checks passed. On a fresh database `go run ./cmd/migrate` applied both versions. A disposable client enqueued, claimed, and completed one job. After `docker compose restart postgres` and a health wait, a separate client read back the same succeeded job, result, and one succeeded attempt.
- Worker runtime. `go test -count=3 ./internal/worker` passed the slot-bound, timeout, panic, redaction, and shutdown checks. Build, vet, unit, race, and tagged PostgreSQL race checks passed.
- Worker command. `go build -o ./bin/taskforge-worker.exe ./cmd/worker` and `go run ./cmd/migrate` passed. Two independently started worker binaries with one slot each shared a fresh database and completed 120 jobs. PostgreSQL recorded 120 successful results, 120 succeeded attempt rows, and two distinct process IDs. All jobs used one attempt. Build, vet, unit, race, and tagged PostgreSQL race checks passed.
- Lease renewal. `go test -count=3 ./internal/worker -run 'TestLeaseLoss|TestRenewal'` and `go test -count=3 -tags=integration ./internal/storage/postgres -run 'TestRenew|TestFinish'` passed. They covered transient errors, handler cancellation, expiry, stale tokens, and cancellation observation. Full build, vet, unit, race, and tagged PostgreSQL race checks passed.
- Retry policy. `go test ./internal/retry ./internal/worker` verified jitter bounds, saturation, redaction, and permanent error classification. `go test -count=3 -tags=integration ./internal/storage/postgres -run TestFinish` verified delayed eligibility, stale ownership after a retry, one-attempt and two-attempt budgets, and attempt outcomes. Full build, vet, unit, race, and tagged PostgreSQL race checks passed.
- Crash recovery. `go test -count=3 -tags=integration ./internal/storage/postgres ./internal/worker -run TestRecover` passed four competing sweeps and three separate-process kill drills. A replacement worker waited for expiry, closed the first attempt as `lease_expired`, then succeeded on attempt two. Build, vet, unit, race, and tagged PostgreSQL race checks passed.
- Worker liveness. `go test -count=3 ./internal/worker -run TestRunReportsLiveness` verified initial and periodic heartbeats. `go test -count=3 -tags=integration ./internal/storage/postgres -run TestHeartbeat` checked timestamps and process metadata in PostgreSQL. Build, vet, unit, race, and tagged PostgreSQL race checks passed.
- Cancellation. `go test -count=3 -tags=integration ./internal/storage/postgres -run TestCancel` passed repeated requests, stale acknowledgements, and 36 completion-versus-cancellation races. Build, vet, unit, race, and tagged PostgreSQL race checks passed.
- Replay. `go test -count=3 -tags=integration ./internal/storage/postgres -run TestReplay` verified one replay per key with twenty concurrent writers, preservation of the original job and attempts, rejection of pending jobs, and separate enqueue key scope. Build, vet, unit, race, and tagged PostgreSQL race checks passed.
- HTTP submission and inspection. `go test -count=3 -tags=integration ./internal/api` verified auth, request validation, idempotent status codes, error envelopes, readiness responses, and lease-token redaction. `go test ./internal/api -run TestHTTPDeadline` verified request deadlines and unknown-length body limits. Build, vet, unit, race, and tagged PostgreSQL race checks passed. The pinned kin-openapi v0.154.0 CLI validated `docs/openapi.yaml`.
- HTTP operations. `go test -count=3 -tags=integration ./internal/api -run TestHTTPCancelAndReplay` verified pending and running cancellation responses, state conflicts, required replay keys, and repeat replay results. Build, vet, unit, race, PostgreSQL race, and OpenAPI checks passed.
- Paged reads. `go test -count=3 -tags=integration ./internal/api -run TestHTTPLists` verified all four lists, filtered summaries, pagination, liveness, invalid input, and lease-token redaction. Build, vet, unit, race, PostgreSQL race, and OpenAPI checks passed.
- End-to-end producer examples. `go run ./examples local-report-go`, `node examples/submit.ts local-report-ts`, and `python examples/submit.py local-report-py` passed against separate authenticated API and worker commands on a fresh database with all five migrations. HTTP detail and history showed three succeeded jobs, each with one attempt and the expected report count and total. Repeating the Python key returned the original ID, and PostgreSQL contained exactly three jobs. Build, vet, unit, race, PostgreSQL race, and OpenAPI checks passed.
- Readiness and logs. Unit checks verified that request logs redact headers, query values, keys, and payloads, and that drain clears worker readiness. `go test -count=1 -tags=integration ./internal/storage/postgres -run TestCheckSchema` verified incompatible schema and unavailable database handling. With a fresh database, the real API returned liveness HTTP 200 and readiness 503. After migrations, both API listeners and the registered worker returned readiness 200. Build, vet, unit, race, and tagged PostgreSQL race checks passed.
- Prometheus metrics. `go test -race ./internal/observability -run TestMetrics` parsed the scrape with the Prometheus parser, checked fixed labels and sample values, and verified registry exposition. `go test -count=1 -tags=integration ./internal/storage/postgres -run TestBacklog` verified counts and oldest due age on PostgreSQL. Build, vet, unit, race, PostgreSQL race, and OpenAPI checks passed.
- Container deployment. `docker compose config --quiet` and `docker compose up -d --build --wait --scale worker=2` passed for an isolated project. The migration exited zero before healthy API and worker checks. Image inspection returned UID and GID 65532. A quick-start job succeeded, two workers registered, and metrics were available on the private listener. Go build, vet, unit, race, PostgreSQL race, and `make fmt-check build` passed.

## Decisions / deviations
- Initial choices: PostgreSQL coordination, trusted Go handlers, HTTP producers, at-least-once attempts, finite retry budgets, per-attempt fenced leases.
- The workspace contained the specification archive and lacked Git metadata. The supplied files are preserved in the initial commit.
- The module uses the local name `taskforge` pending a repository hosting path.
- Local API and worker operations listeners use distinct default ports, 9090 and 9091. Set `METRICS_ADDR` per process when running additional workers on one host.
- PostgreSQL 17.12, pgx v5.14.0, and Goose v3.30.2 are pinned. The first concurrent migration check exposed search-path-dependent version tracking. The runner now uses `public.goose_db_version` explicitly and passed on a fresh database.

## Blockers / known limitations
- The workflow has been validated locally. No hosted CI run exists for the local Git repository.
- Design limitations: possible duplicate external effects, single database failure domain, cooperative cancellation and strict-priority starvation.
- Optional SDKs, dashboard, distributed quotas/fairness, Redis and tracing deferred.

## Update template (one entry per completed or partial slice)
- Date / milestone / slice:
- Status: completed / partial / blocked
- Behavior implemented and actual files:
- Verification: exact commands, pass/fail/skip, reason where applicable:
- Commit subject (or prior known commit ID):
- Learning note path:
- Decision/deviation or remaining risk:
- Next action:

Keep this file concise and factual; milestone checklist changes only when acceptance gates are all verified. Do not insert the current commit's hash into its own contents.
