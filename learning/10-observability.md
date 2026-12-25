# Metrics and operations

**Status:** Pending implementation (M5). This is a design-level preview, not an explanation of existing code.

## What it will do
Structured logs, readiness checks and low-cardinality metrics reveal backlog, attempt outcomes and worker utilization. Compose launches the service and database predictably.

## Go concept to explain
slog, HTTP/Prometheus instrumentation, validated config.

## Failure behavior to demonstrate
DB outage means not ready; metric and log labels must not leak payloads or secrets.

## Implementation update
After the corresponding slice lands, replace this preview with actual source paths and symbols, 3–5 clear steps describing execution, a small code excerpt if helpful, and one verified test/demo command. Record any behavior that differs from the design. No invented code or results.
