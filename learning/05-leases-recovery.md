# Leases and crash recovery

**Status:** Pending implementation (M3). This is a design-level preview, not an explanation of existing code.

## What it will do
Leases give an attempt temporary ownership. Renewal keeps ownership alive; recovery safely transitions expired jobs for a later attempt.

## Go concept to explain
Tickers, cancellation, short DB transactions and unique fencing tokens.

## Failure behavior to demonstrate
A process crash leaves a running row; the recovery loop detects expiry. Old tokens cannot modify the row.

## Implementation update
After the corresponding slice lands, replace this preview with actual source paths and symbols, 3–5 clear steps describing execution, a small code excerpt if helpful, and one verified test/demo command. Record any behavior that differs from the design. No invented code or results.
