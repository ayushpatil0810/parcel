//go:build integration

package postgres

import (
	"context"
	"errors"
	"testing"
	"time"

	"taskforge/internal/queue"
	"taskforge/internal/testpostgres"
)

func TestFinishSchedulesRetryAndEnforcesBudget(t *testing.T) {
	pool := testpostgres.New(t)
	store := New(pool, 5*time.Second)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()

	const delay = time.Hour
	for _, budget := range []int{1, 2} {
		enqueued, _, err := store.Enqueue(ctx, queue.Submission{
			Type: "report", Payload: []byte(`{}`), MaxAttempts: &budget,
		})
		if err != nil {
			t.Fatal(err)
		}
		claim := func() queue.Job {
			t.Helper()
			job, ok, err := store.Claim(ctx, []string{"default"}, testWorkerID, time.Minute)
			if err != nil || !ok || job.ID != enqueued.ID || job.Lease == nil {
				t.Fatalf("claim got %s, claimed=%t, error=%v", job.ID, ok, err)
			}
			return job
		}
		first := claim()
		current := first
		failure := queue.Completion{ErrorSummary: "temporary failure", RetryDelay: delay}
		job, err := store.Finish(ctx, current.ID, current.Lease.Owner, failure)
		if err != nil {
			t.Fatal(err)
		}
		if budget == 2 {
			if job.Status != queue.Pending || job.Lease != nil || job.CompletedAt != nil ||
				job.Attempts != 1 || job.RunAt.Sub(job.UpdatedAt) != delay {
				t.Fatalf("invalid retry job: %+v", job)
			}
			if _, ok, err := store.Claim(ctx, []string{"default"}, testWorkerID, time.Minute); err != nil || ok {
				t.Fatalf("delayed retry was eligible, claimed=%t, error=%v", ok, err)
			}
			if _, err := pool.Exec(ctx, `UPDATE taskforge.jobs SET run_at = statement_timestamp()
				WHERE id = $1::text::uuid`, job.ID); err != nil {
				t.Fatal(err)
			}
			current = claim()
			if current.Attempts != 2 || current.Lease.Token == first.Lease.Token {
				t.Fatalf("retry reused attempt ownership: %+v", current)
			}
			if _, err := store.Finish(ctx, first.ID, first.Lease.Owner, queue.Completion{}); !errors.Is(err, queue.ErrLostLease) {
				t.Fatalf("old owner returned %v after a newer claim", err)
			}
			job, err = store.Finish(ctx, current.ID, current.Lease.Owner, failure)
			if err != nil {
				t.Fatal(err)
			}
		}
		if job.Status != queue.DeadLetter || job.Lease != nil || job.CompletedAt == nil || job.Attempts != budget {
			t.Fatalf("budget %d did not dead-letter: %+v", budget, job)
		}
		var retries, deadLetters int
		err = pool.QueryRow(ctx, `SELECT count(*) FILTER (WHERE outcome = 'retry'),
			count(*) FILTER (WHERE outcome = 'dead_letter')
			FROM taskforge.job_attempts WHERE job_id = $1::text::uuid`, job.ID).Scan(&retries, &deadLetters)
		if err != nil || retries != budget-1 || deadLetters != 1 {
			t.Fatalf("budget %d history retries=%d, dead_letters=%d, error=%v", budget, retries, deadLetters, err)
		}
	}
}
