# Retry and dead-letter

[retry.Policy.Delay](../internal/retry/policy.go) calculates a delay between half and all of a capped exponential backoff. `RETRY_BASE` and `RETRY_CAP` default to one second and five minutes.

1. [Worker.runHandler](../internal/worker/worker.go) classifies a panic, timeout, or ordinary handler error as a retryable failure. Registrations can use [worker.Permanent](../internal/worker/registry.go) for permanent errors.
2. The worker supplies a safe summary and a jittered delay when there is retry budget.
3. [Store.Finish](../internal/storage/postgres/finish.go) rechecks the lease and budget. It returns the job to pending with PostgreSQL time plus the delay, or moves the job to dead-letter.
4. The same transaction closes the attempt with its own outcome. The next claim consumes the next attempt.

```go
half := ceiling / 2
return half + sample(ceiling-half+1)
```

An injected sampling function lets tests verify both boundaries without relying on chance. The doubling loop checks the cap before multiplication. No active lease remains on a delayed job, and it stays ineligible until its scheduled time.

Run `go test ./internal/retry` and, with the [integration database](../README.md#postgresql-integration-tests), `go test -count=1 -tags=integration ./internal/storage/postgres -run TestFinishSchedulesRetry`. The integration test covers delayed eligibility, token replacement, and a one-attempt budget.
