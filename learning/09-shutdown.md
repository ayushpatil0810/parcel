# Graceful shutdown and context

**Status:** Pending implementation (M2/M3). This is a design-level preview, not an explanation of existing code.

## What it will do
A signal stops new claims, lets active jobs drain, then requests cancellation and cleans up within a bound. Leases continue until finalization or recovery.

## Go concept to explain
signal.NotifyContext, WaitGroup, timeouts and resource cleanup.

## Failure behavior to demonstrate
Handlers that ignore cancellation may require process exit; leases later expire and recover.

## Implementation update
After the corresponding slice lands, replace this preview with actual source paths and symbols, 3–5 clear steps describing execution, a small code excerpt if helpful, and one verified test/demo command. Record any behavior that differs from the design. No invented code or results.
