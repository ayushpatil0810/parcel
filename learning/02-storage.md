# Persistence and migrations

**Status:** Pending implementation (M1). This is a design-level preview, not an explanation of existing code.

## What it will do
A database migration establishes the durable job and attempt tables. Store methods translate SQL rows to Go data and enforce atomic state changes.

## Go concept to explain
Structs, pgx connection pooling, transactions, parameterized SQL.

## Failure behavior to demonstrate
A transaction rollback must leave no partial job or attempt state.

## Implementation update
After the corresponding slice lands, replace this preview with actual source paths and symbols, 3–5 clear steps describing execution, a small code excerpt if helpful, and one verified test/demo command. Record any behavior that differs from the design. No invented code or results.
