# Bounded worker pool

**Status:** Pending implementation (M2). This is a design-level preview, not an explanation of existing code.

## What it will do
A fixed number of slots claim jobs only when free. Each slot calls a registered handler and releases resources when it finishes.

## Go concept to explain
Goroutines, context, WaitGroup, handler interfaces.

## Failure behavior to demonstrate
Panic, handler error or timeout must not kill the whole pool. A non-cooperative handler can occupy a slot.

## Implementation update
After the corresponding slice lands, replace this preview with actual source paths and symbols, 3–5 clear steps describing execution, a small code excerpt if helpful, and one verified test/demo command. Record any behavior that differs from the design. No invented code or results.
