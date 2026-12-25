# Retries and dead-letter jobs

**Status:** Pending implementation (M3). This is a design-level preview, not an explanation of existing code.

## What it will do
A retryable failure schedules a future run_at with bounded exponential delay and jitter. Permanent errors or exhausted attempts end in dead-letter.

## Go concept to explain
Pure functions, typed errors, injected random source and table-driven tests.

## Failure behavior to demonstrate
Repeated failures are finite; duplicate external effects are possible after ambiguous completion.

## Implementation update
After the corresponding slice lands, replace this preview with actual source paths and symbols, 3–5 clear steps describing execution, a small code excerpt if helpful, and one verified test/demo command. Record any behavior that differs from the design. No invented code or results.
