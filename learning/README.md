# Implementation walkthroughs

These short notes are a companion to the actual source. Each topic starts as a pending implementation guide. As the agent completes each slice, it must replace the pending status with a crisp explanation of the real code, including links or repository-relative paths, actual symbols, one short flow/example, errors or failure behavior, and a test command that actually works. Add new files for meaningful features that are not covered. Keep the index current.

Suggested reading order:
1. [Go project and configuration](01-foundation.md)
2. [Persistence and migrations](02-storage.md)
3. [Claiming jobs safely](03-atomic-claim.md)
4. [Bounded worker pool](04-worker-pool.md)
5. [Leases and crash recovery](05-leases-recovery.md)
6. [Retry and dead-letter](06-retries.md)
7. [Cancellation and replay](07-cancel-replay.md)
8. [HTTP API and idempotency](08-api.md)
9. [Shutdown and context](09-shutdown.md)
10. [Metrics and operations](10-observability.md)
11. [Tests and benchmarks](11-testing.md)

## Format for each new note
- **What it does:** 1–2 sentences.
- **Where it lives:** real file paths and symbols, not anticipated paths.
- **How it works:** 3–5 ordered steps.
- **Go concept:** one simple explanation with a tiny code snippet from actual implementation when useful.
- **When it fails:** what happens and why.
- **Try it:** one verified test or demo command.

Aim for 150–400 words, less if enough. No generic language tutorial, large code dumps, or fabricated symbols. All initial files are explicitly pending.
