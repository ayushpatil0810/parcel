# Claiming jobs safely

[Store.Claim](../internal/storage/postgres/claim.go) reserves one due job for a worker slot. A committed claim includes the running job and its attempt-history row.

1. Validate the queues, worker ID, and lease duration.
2. Select a due pending job using priority, schedule, creation time, and ID as the ordering. PostgreSQL skips rows locked by other claimants.
3. Move the selected job to running, increment its attempts, and generate a fresh lease token with a database-clock expiry.
4. Insert the matching attempt and return the job in the same statement.

```sql
ORDER BY priority DESC, run_at, created_at, id
LIMIT 1 FOR UPDATE SKIP LOCKED
```

The row lock holds until the statement's transaction ends. The common table expressions pass rows between operations within that transaction. An attempt insert error rolls back the job update. In Go, the `(job, claimed, err)` return distinguishes an empty poll from a database failure. The store gives the statement a context deadline and releases the pool connection when its result has been scanned.

Set up the [integration database](../README.md#postgresql-integration-tests) and run `go test -count=1 -tags=integration ./internal/storage/postgres -run TestClaim`. The tests cover concurrent ownership, ordering, future jobs, queue filters, and rollback when the attempt cannot be inserted.

## Finishing under a lease

[Store.Finish](../internal/storage/postgres/finish.go) locks the running row by worker ID and attempt token. It checks expiry against PostgreSQL statement time after the lock is acquired, then updates the job and closes its attempt in a short transaction. Both rows receive the same completion timestamp. A missing, stale, or expired owner gets `queue.ErrLostLease`. An attempt update failure rolls back the job update. Run the same integration command with `-run TestFinish` to verify those paths.
