# Cancellation and replay

[Store.Cancel](../internal/storage/postgres/cancel.go) records an operator's cancellation in PostgreSQL. It locks the job before deciding how to proceed.

1. A pending job becomes cancelled immediately. Repeating the request keeps its original timestamps.
2. A running job keeps its lease and gains `cancel_requested_at`. Renewal reports the request to the handler's worker.
3. [Store.Finish](../internal/storage/postgres/finish.go) and cancellation compete for the same row lock. A committed request makes the current owner finalize as cancelled. If completion wins, cancellation returns a state conflict.
4. [Store.Recover](../internal/storage/postgres/recovery.go) makes an expired, cancellation-requested job terminal and closes the expired attempt.

```sql
SELECT ... FROM taskforge.jobs WHERE id = $1 FOR UPDATE
```

Row locking serializes changes across worker and producer processes. A cancelled handler must cooperate with its context. Already committed effects outside the queue can persist.

With the [integration database](../README.md#postgresql-integration-tests), run `go test -count=1 -tags=integration ./internal/storage/postgres -run TestCancel` to verify idempotence, stale acknowledgement fencing, and competing completion.
