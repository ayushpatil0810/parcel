# Tests and benchmarks

**Status:** Pending implementation (M1–M6). This is a design-level preview, not an explanation of existing code.

## What it will do
Unit tests exercise pure rules. Real PostgreSQL integration tests exercise locks, leases and recovery. Benchmarks record actual workload and throughput.

## Go concept to explain
Table-driven tests, synchronization, race detector, benchmarks and profiling.

## Failure behavior to demonstrate
A skipped DB test does not prove correctness; numbers must come from measured runs.

## Implementation update
After the corresponding slice lands, replace this preview with actual source paths and symbols, 3–5 clear steps describing execution, a small code excerpt if helpful, and one verified test/demo command. Record any behavior that differs from the design. No invented code or results.
