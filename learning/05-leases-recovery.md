# Leases and crash recovery

[Store.Renew](../internal/storage/postgres/lease.go) extends a running attempt only when its job, worker, and token match and PostgreSQL still considers the lease live. It reports whether cancellation was requested.

1. The claim loop records the local monotonic start of the claim request.
2. [Worker.keepLease](../internal/worker/lease.go) periodically renews ownership. A successful renewal moves the conservative local deadline to the start of that renewal request plus the lease duration.
3. Temporary failures get a short retry within the last confirmed lease window. A stale token or exhausted window cancels the handler.
4. Renewal continues while the worker finalizes. It ends when the attempt is finished or ownership is lost.

```go
nextLimit := started.Add(w.options.LeaseTTL)
safeUntil.Store(&nextLimit)
```

The local deadline uses elapsed time from this process. PostgreSQL evaluates actual expiry using its statement clock after acquiring the row lock. The worker keeps a lower bound so it can stop work when database ownership becomes uncertain without comparing two hosts' clocks.

Run `go test ./internal/worker -run 'TestLeaseLoss|TestRenewal'` for handler cancellation and transient renewal failures. With the [integration database](../README.md#postgresql-integration-tests), run `go test -count=1 -tags=integration ./internal/storage/postgres -run TestRenew` for database fencing and cancellation observation.

## Recovering an expired attempt

[Store.Recover](../internal/storage/postgres/recovery.go) locks a bounded batch of expired jobs and skips rows other recovery transactions hold. It rechecks expiry and the token, then clears the lease and closes the attempt as `lease_expired` in the same transaction. A cancelled job becomes terminal. A job with budget gets a retry schedule, otherwise it goes to dead-letter.

Each worker runs a sweep on `RECOVERY_INTERVAL`. The crash test starts a separate worker process, waits until it has entered its handler, kills it, and waits for a replacement worker to recover and complete the job. Run `go test -count=1 -tags=integration ./internal/worker -run TestRecoverAfterWorkerProcessKill`.

## Reporting worker liveness

[Store.Heartbeat](../internal/storage/postgres/workers.go) inserts a process ID, queue list, capacity, and PostgreSQL timestamps. Later calls advance `last_seen_at` while preserving the original `started_at`. `Worker.Run` sends the first heartbeat before claiming and stops reporting when drain starts. A worker's liveness and a job's lease have separate database records. Run `go test -count=1 -tags=integration ./internal/storage/postgres -run TestHeartbeat` to check timestamp updates.
