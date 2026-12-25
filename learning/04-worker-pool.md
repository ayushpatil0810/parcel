# Bounded worker pool

[worker.Registry](../internal/worker/registry.go) registers trusted Go handlers and rejects duplicate types. [worker.New](../internal/worker/worker.go) copies the registry and the queue list. A running worker uses those copies.

1. `Worker.Run` starts exactly the configured number of slot goroutines.
2. Each slot claims one due job when idle. Empty polls wait with jitter. Database failures use bounded backoff.
3. `Worker.execute` runs the registered handler with a deadline. It accounts for time spent claiming and reserves time to finalize before the lease expires.
4. The slot attempts fenced finalization before polling again.

```go
for range w.options.Concurrency {
    slots.Go(func() { w.runSlot(ctx, active) })
}
```

Each goroutine owns one execution slot for the life of the worker. Handlers run inside their slot, so a blocked handler occupies its capacity until it returns. An exception created by `panic` is caught at the handler boundary. Failed attempts store a fixed summary that omits any sensitive error text. A late successful return after the deadline is recorded as a timeout.

Run `go test ./internal/worker -run 'TestRunLimitsClaimsAndDrainsActiveJobs|TestHandler'` to check capacity, deadline handling, and redaction.

[cmd/worker](../cmd/worker/main.go) is the composition root. It creates a fresh process ID and a bounded pgx pool, registers `noop`, and starts `Worker.Run` after checking the database connection. Use the [local worker demo](../README.md#local-worker) to see the job result and attempt count.
