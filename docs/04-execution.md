# Execution engine

## Worker model
- Start one process identity and a configured number of fixed execution slots (default 8). Each goroutine claims when idle, runs at most one job, and finalizes before claiming again. Use a context-aware idle poll interval with jitter (e.g. 250 ms); back off after DB errors (bounded). No prefetch beyond free slots.
- Each worker has an allow-list of queues and a registry of trusted handler types. Define a small handler contract such as `Handle(ctx context.Context, job Job) (json.RawMessage, error)`. Registration occurs before starting the worker; reject duplicates.
- Validate handler-specific payloads. Unrecognized type, invalid handler payload and explicit permanent errors are non-retryable. Other errors are retryable unless cancellation/lost lease. Recover handler panics locally, log safely, and classify as retryable; never allow one panic to kill the entire worker.
- Worker deployments consuming the same queue must support its job types; otherwise use separate queues. API knows input shape, not arbitrary executable code.

## Timing
Defaults: lease TTL 30s, renewal 10s, idle poll 250ms, recovery sweep 5s, worker heartbeat 10s, worker stale after 30s, handler timeout 60s unless supplied, drain grace 30s. Validate renewal interval < lease TTL/2, positive values, reasonable maxima and a DB timeout shorter than renewal interval. Use context.WithTimeout for handler deadline; keep lease renewal active separately while handler runs, until finalization or ownership loss.
- If renewal says lease lost, cancel handler, stop attempting DB transitions and log loss. If a renewal query temporarily fails, retry with bounded delay within the safety window; stop executing cooperatively if ownership cannot be established by conservative elapsed-time deadline. No unsafe local assumptions about DB wall clock. Never claim new work into a slot whose handler has not returned.
- A Go context cannot forcibly kill a non-cooperative handler. Require handlers to respect context and document that stale handlers may continue external effects; database fencing protects state, not external side effects.
- Timeout/cancellation requests cancel handler context. Treat deadline as retryable unless attempts exhausted. If handler returns after timeout, do not record success. Use a separate bounded context for DB finalization so handler cancellation does not cancel cleanup.

## Retry policy
Use a pure function with injected RNG for tests:
`capDelay = min(maxDelay, baseDelay * 2^(attempt-1))`, saturated safely to avoid overflow; choose uniformly between capDelay/2 and capDelay (equal jitter). Defaults base 1s, cap 5m. First failed attempt schedules the first delay; no delay for terminal outcomes. Use DB time plus delay for run_at. Retain last error summary and attempt record. A retry consumes budget only when subsequently claimed.

## Cancellation and replay
- Pending cancel -> terminal cancelled immediately.
- Running cancel -> store cancel_requested_at atomically; API reports accepted request rather than guaranteed stop. Owner observes it during renewal and cancels handler; on return/expiry, transition to cancelled. Cancellation cannot undo already-completed external effects.
- Terminal repeated cancellation of cancelled job returns same state; succeeded/dead_letter conflict.
- Replay dead-letter only; create new job with lineage and fresh retry budget; original untouched. Replays require request idempotency key; namespace replay keys separately from submission keys or document a distinct operation scope. Replay copies payload and config, defaults to immediate execution.

## Shutdown
On SIGINT/SIGTERM: stop new claims, cancel idle polling, keep active renewals and allow handlers to finish within grace. After grace, cancel handler contexts; allow bounded cleanup/finalization. If not cooperative, process exits after hard cleanup bound; expired lease is recovered later. Never mark success for a job whose ownership is uncertain. Do not release a lease early while a handler may still run. Stop recovery/worker-heartbeat loops, close pools after active DB work, expose not-ready while draining. Use WaitGroup or equivalent without goroutine leaks.

## Failure contract
- At-least-once attempt semantics, bounded by max_attempts and availability. Client/worker may see ambiguous network errors around commits. API submission idempotency and conditional completion make retries safe for durable state.
- Database unavailable -> API returns temporary failure; workers back off and cancel ownership-uncertain execution. No fake success or in-memory fallback.
- Crash before commit: no claim; crash after claim: lease recovery; crash after external effect: possible duplicate side effect; crash after successful completion commit: terminal immutable state.
