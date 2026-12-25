//go:build integration

package postgres

import (
	"context"
	"testing"
	"time"

	"taskforge/internal/queue"
	"taskforge/internal/retry"
	"taskforge/internal/testpostgres"
)

func TestRecoverConcurrentSweepsApplyExpiryTransitions(t *testing.T) {
	pool := testpostgres.New(t)
	store := New(pool, 5*time.Second)
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()

	requeued := enqueueAndClaim(t, ctx, store)
	cancelled := enqueueAndClaim(t, ctx, store)
	live := enqueueAndClaim(t, ctx, store)
	budget := 1
	_, _, err := store.Enqueue(ctx, queue.Submission{
		Type: "report", Payload: []byte(`{}`), MaxAttempts: &budget,
	})
	if err != nil {
		t.Fatal(err)
	}
	exhausted, ok, err := store.Claim(ctx, []string{"default"}, testWorkerID, time.Minute)
	if err != nil || !ok {
		t.Fatalf("claim final attempt, claimed=%t, error=%v", ok, err)
	}
	for _, id := range []string{requeued.ID, cancelled.ID, exhausted.ID} {
		if _, err := pool.Exec(ctx, `UPDATE taskforge.jobs SET lease_expires_at = statement_timestamp(),
			cancel_requested_at = CASE WHEN $2::boolean THEN statement_timestamp() END
			WHERE id = $1::text::uuid`, id, id == cancelled.ID); err != nil {
			t.Fatal(err)
		}
	}

	policy := retry.Policy{Base: time.Hour, Cap: time.Hour}
	type sweepResult struct {
		count int
		err   error
	}
	const sweepers = 4
	start := make(chan struct{})
	results := make(chan sweepResult, sweepers)
	for range sweepers {
		go func() {
			<-start
			count, err := store.Recover(ctx, 2, policy)
			results <- sweepResult{count, err}
		}()
	}
	close(start)
	total := 0
	for range sweepers {
		result := <-results
		if result.err != nil {
			t.Fatal(result.err)
		}
		if result.count > 2 {
			t.Fatalf("sweep exceeded batch limit: %d", result.count)
		}
		total += result.count
	}
	if total != 3 {
		t.Fatalf("sweeps recovered %d jobs, want 3", total)
	}

	for _, tt := range []struct {
		id     string
		status queue.Status
	}{
		{requeued.ID, queue.Pending},
		{cancelled.ID, queue.Cancelled},
		{exhausted.ID, queue.DeadLetter},
		{live.ID, queue.Running},
	} {
		job, err := store.Get(ctx, tt.id)
		if err != nil || job.Status != tt.status || job.Attempts != 1 || (job.Lease != nil) != (tt.status == queue.Running) {
			t.Fatalf("unexpected recovery state: %+v, error=%v", job, err)
		}
		var outcome queue.AttemptOutcome
		err = pool.QueryRow(ctx, `SELECT outcome FROM taskforge.job_attempts WHERE job_id = $1::text::uuid`, job.ID).Scan(&outcome)
		want := queue.AttemptLeaseExpired
		if tt.status == queue.Running {
			want = queue.AttemptRunning
		}
		if err != nil || outcome != want {
			t.Fatalf("attempt outcome=%s, want %s, error=%v", outcome, want, err)
		}
		if tt.status == queue.Pending {
			delay := job.RunAt.Sub(job.UpdatedAt)
			if delay < time.Hour/2 || delay > time.Hour {
				t.Fatalf("retry delay = %s, outside policy range", delay)
			}
		}
	}
}
