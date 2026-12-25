# Cancellation and replay

**Status:** Pending implementation (M3). This is a design-level preview, not an explanation of existing code.

## What it will do
Pending jobs cancel immediately; running jobs receive a persisted cancellation request. Replay creates a new job linked to the old dead-letter row.

## Go concept to explain
Context cancellation, conditional state transitions, immutable history.

## Failure behavior to demonstrate
Cancellation is cooperative and cannot undo external effects. Replaying the same request key must not create duplicates.

## Implementation update
After the corresponding slice lands, replace this preview with actual source paths and symbols, 3–5 clear steps describing execution, a small code excerpt if helpful, and one verified test/demo command. Record any behavior that differs from the design. No invented code or results.
