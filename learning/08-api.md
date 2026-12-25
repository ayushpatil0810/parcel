# HTTP API and idempotency

**Status:** Pending implementation (M4). This is a design-level preview, not an explanation of existing code.

## What it will do
HTTP handlers validate requests, call queue operations, and map domain outcomes into HTTP status codes. A unique key and fingerprint deduplicate submissions.

## Go concept to explain
net/http, JSON decoding, middleware, errors.Is/As and context propagation.

## Failure behavior to demonstrate
Invalid requests are rejected; conflicting reuse of a key returns 409; no secret leakage.

## Implementation update
After the corresponding slice lands, replace this preview with actual source paths and symbols, 3–5 clear steps describing execution, a small code excerpt if helpful, and one verified test/demo command. Record any behavior that differs from the design. No invented code or results.
