# Milestones and acceptance gates

Implement in dependency order. Each milestone contains several atomic commits; split further at natural behavioral boundaries. At every slice update progress.md and the relevant learning/ guide. Do not implement optional scope before M0–M6 gates pass. If environment prevents a gate, clearly record it and do not represent it as passed.

## M0 — Repository foundation
- Inspect existing repo; initialize module, package structure only as needed, config types, README commands, .gitignore, pinned toolchain, CI skeleton, local PostgreSQL Compose + migration runner.
- Choose actual Go/PG/pgx/migration tool versions and record them. Create docs/openapi.yaml when implementing API, not a fake full contract.
- Gate: fresh Go build/tests/vet; local DB reachable; migrations command documented; CI configuration valid; no committed secrets. Atomic examples: scaffold module, configure DB/migrations, add baseline CI.

## M1 — Durable queue
- Define job/attempt states and errors; schema and constraints; enqueue/get/list storage; idempotency; atomic claim/attempt insert; fenced finalization.
- Write real DB concurrency tests from docs/07. Keep worker out until operations verified.
- Gate: fresh migration succeeds; concurrent submission and claim tests pass; future jobs excluded; stale ownership rejected; transaction rollback leaves no partial attempts; durable rows survive restart.
- Suggested commits: schema/domain, enqueue and idempotency, claims, completion/state invariants.

## M2 — Worker runtime
- Registry, fixed execution slots, polling, handlers, deadlines, error/panic recovery, graceful drain; local CLI example using trusted no-op/report handler.
- Gate: bounded concurrency proven, multiple processes share queue safely, no duplicate valid ownership, no leaks in tests, timeout and shutdown tests pass. Job effects may be duplicated after loss of ownership; never claim exactly-once.
- Suggested commits: handler registry, pool, timeout, graceful shutdown.

## M3 — Reliability
- Lease renewal, worker registration/heartbeat, recovery sweeps, bounded retry with jitter, dead-letter, cancellation, replay.
- Gate: stale workers rejected, expired attempts requeued/dead-lettered correctly, concurrent sweeps safe, kill-worker integration demonstration passes, retry limits and cancellation races verified, replay preserves original and is idempotent.
- Suggested commits: lease renewal, retry policy, recovery, cancellation, replay. Keep incomplete features internal until contracts work.

## M4 — HTTP interface
- Implement endpoints incrementally; validation, auth, request IDs, error mapping, pagination, OpenAPI and curl examples. Keep API and worker runnable independently.
- Gate: real API tests (including DB integration) for submit/status/list/cancel/replay/attempts/queues/workers, body limits and auth; realistic end-to-end producer -> worker -> result; OpenAPI conforms to actual implementation.
- Suggested commits: middleware, submit/read, operations, list/metrics-facing queries.

## M5 — Operations and verification
- Metrics, logs, readiness, Docker multi-stage runtime, Compose API/workers migration order, runbook, full CI, reproducible failure drills.
- Gate: fresh clone one-command setup verified; scale workers, induce failure/crash, recovery and drain demonstrated; logs don't leak secrets; metric labels bounded; full unit/race/integration/build checks pass.
- Suggested commits: logging/readiness, metrics, image/Compose, verified CI/runbook.

## M6 — Performance and release evidence
- Implement benchmark harness, run workloads, capture actual results and architecture docs; make measurable optimizations if warranted. Prepare original repository README with feature list, limitations, diagrams, demo and commands.
- Gate: benchmark report includes environment and raw evidence, known bottlenecks and correctness constraints. README setup verified; all prior gates remain green; progress and implementation walkthroughs current. Tag a local release only if repository owner requested it.
- Suggested commits: harness, measured report, documentation, isolated optimization with before/after test results.

## M7 — Optional enhancements
Only with clear value and independent acceptance criteria: producer SDKs and examples, operations dashboard, distributed quotas/fairness, Redis backend experiments, tracing. Do not change core semantics silently. Each optional feature must include design, tests, docs, learning/ note and atomic commits. Track deferred scope rather than promising it.

## Release checklist
- No placeholder routes, test bypass, secrets, or unsupported claims.
- All required gates verified; documented constraints (finite attempts, possible duplicate side effects, single DB failure domain, priority starvation).
- Installation, run, submit, inspect, cancel, replay, recover, metrics, test and benchmark commands verified.
- progress.md and learning/ describe real implementation; complete local Git history is coherent and clean apart from preserved unrelated changes.
