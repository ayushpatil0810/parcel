# Claiming jobs safely

**Status:** Pending implementation (M1). This is a design-level preview, not an explanation of existing code.

## What it will do
A worker selects a due job using row locks and updates ownership in one short transaction. SKIP LOCKED allows other workers to claim different rows.

## Go concept to explain
Transactions, concurrency, conditional updates; a mutex alone cannot coordinate independent processes.

## Failure behavior to demonstrate
A new attempt token fences stale writes; an empty queue is not an error.

## Implementation update
After the corresponding slice lands, replace this preview with actual source paths and symbols, 3–5 clear steps describing execution, a small code excerpt if helpful, and one verified test/demo command. Record any behavior that differs from the design. No invented code or results.
