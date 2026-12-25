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
