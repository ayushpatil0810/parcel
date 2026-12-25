//go:build integration

package postgres

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	"taskforge/internal/queue"
	"taskforge/internal/testpostgres"
)

const testWorkerID = "e304f131-51de-4125-9ab9-e5b83b01cca1"

func TestClaimOrdersDueJobsAndFiltersQueues(t *testing.T) {
	pool := testpostgres.New(t)
	store := New(pool, 5*time.Second)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()

	var dbNow time.Time
	if err := pool.QueryRow(ctx, `SELECT statement_timestamp()`).Scan(&dbNow); err != nil {
		t.Fatal(err)
	}
	older, newer, future := dbNow.Add(-2*time.Hour), dbNow.Add(-time.Hour), dbNow.Add(time.Hour)
	low, high := 0, 9
	enqueue := func(name string, priority *int, runAt *time.Time) queue.Job {
		t.Helper()
		job, _, err := store.Enqueue(ctx, queue.Submission{
			Queue: name, Type: "report", Payload: []byte(`{}`), Priority: priority, RunAt: runAt,
		})
		if err != nil {
			t.Fatal(err)
		}
		return job
	}
	oldHigh := enqueue("reports", &high, &older)
	newHigh := enqueue("reports", &high, &newer)
	oldLow := enqueue("reports", &low, &older)
	futureHigh := enqueue("reports", &high, &future)
	otherQueue := enqueue("email", &high, &older)
	cancelled := enqueue("reports", &high, &older)
	if _, err := pool.Exec(ctx, `UPDATE taskforge.jobs SET status = 'cancelled',
		completed_at = statement_timestamp() WHERE id = $1::text::uuid`, cancelled.ID); err != nil {
		t.Fatal(err)
	}

	for _, want := range []queue.Job{oldHigh, newHigh, oldLow} {
		job, ok, err := store.Claim(ctx, []string{"reports"}, testWorkerID, time.Minute)
		if err != nil || !ok || job.ID != want.ID {
			t.Fatalf("claim got %s, claimed=%t, error=%v, want %s", job.ID, ok, err, want.ID)
		}
		if job.Status != queue.Running || job.Attempts != 1 || job.Lease == nil ||
			job.Lease.WorkerID != testWorkerID || job.Lease.ExpiresAt.Sub(job.UpdatedAt) != time.Minute {
			t.Fatalf("invalid running job: %+v", job)
		}
	}
	if _, ok, err := store.Claim(ctx, []string{"reports"}, testWorkerID, time.Minute); err != nil || ok {
		t.Fatalf("expected empty queue, got claimed=%t, error=%v", ok, err)
	}
	for _, want := range []queue.Job{futureHigh, otherQueue, cancelled} {
		job, err := store.Get(ctx, want.ID)
		if err != nil || job.Attempts != 0 {
			t.Fatalf("ineligible job %s changed: attempts=%d, error=%v", want.ID, job.Attempts, err)
		}
	}
}

func TestClaimConcurrentOwnership(t *testing.T) {
	pool := testpostgres.New(t)
	store := New(pool, 5*time.Second)
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()

	const jobs, workers = 48, 8
	for range jobs {
		if _, _, err := store.Enqueue(ctx, queue.Submission{Type: "report", Payload: []byte(`{}`)}); err != nil {
			t.Fatal(err)
		}
	}
	type workerResult struct {
		jobs []queue.Job
		err  error
	}
	start := make(chan struct{})
	results := make(chan workerResult, workers)
	for i := range workers {
		go func() {
			<-start
			workerID := fmt.Sprintf("00000000-0000-4000-8000-%012x", i+1)
			var claimed []queue.Job
			for {
				job, ok, err := store.Claim(ctx, []string{"default"}, workerID, time.Minute)
				if err != nil || !ok {
					results <- workerResult{claimed, err}
					return
				}
				claimed = append(claimed, job)
			}
		}()
	}
	close(start)

	owners := make(map[string]queue.Owner, jobs)
	tokens := make(map[string]bool, jobs)
	for range workers {
		result := <-results
		if result.err != nil {
			t.Fatal(result.err)
		}
		for _, job := range result.jobs {
			if _, exists := owners[job.ID]; exists {
				t.Fatalf("two claims for %s", job.ID)
			}
			if job.Lease == nil || job.Lease.Token == "" || tokens[job.Lease.Token] {
				t.Fatalf("missing or duplicate attempt token for %s", job.ID)
			}
			owners[job.ID] = job.Lease.Owner
			tokens[job.Lease.Token] = true
		}
	}
	if len(owners) != jobs {
		t.Fatalf("claimed %d jobs, want %d", len(owners), jobs)
	}
	var matching int
	err := pool.QueryRow(ctx, `SELECT count(*) FROM taskforge.job_attempts a
		JOIN taskforge.jobs j ON j.id = a.job_id
		WHERE a.attempt_number = 1 AND j.attempts = 1 AND a.outcome = 'running'
			AND a.lease_token = j.lease_token AND a.worker_id = j.worker_id`).Scan(&matching)
	if err != nil || matching != jobs {
		t.Fatalf("matching attempt rows = %d, error = %v", matching, err)
	}
}

func TestClaimRollsBackOnAttemptInsertFailure(t *testing.T) {
	pool := testpostgres.New(t)
	store := New(pool, 5*time.Second)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()

	initial, _, err := store.Enqueue(ctx, queue.Submission{Type: "report", Payload: []byte(`{}`)})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `ALTER TABLE taskforge.job_attempts
		ADD CONSTRAINT induced_claim_failure CHECK (attempt_number > 1)`); err != nil {
		t.Fatal(err)
	}
	_, claimed, err := store.Claim(ctx, []string{"default"}, testWorkerID, time.Minute)
	var pgErr *pgconn.PgError
	if claimed || !errors.As(err, &pgErr) || pgErr.ConstraintName != "induced_claim_failure" {
		t.Fatalf("expected attempt insert failure, claimed=%t, error=%v", claimed, err)
	}
	job, err := store.Get(ctx, initial.ID)
	if err != nil || job.Status != queue.Pending || job.Attempts != 0 || job.Lease != nil {
		t.Fatalf("job changed after a failed claim: %+v, error=%v", job, err)
	}
	var attempts int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM taskforge.job_attempts`).Scan(&attempts); err != nil || attempts != 0 {
		t.Fatalf("attempts = %d after rollback, error=%v", attempts, err)
	}
}
