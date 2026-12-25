//go:build integration

package postgres

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	"taskforge/internal/queue"
	"taskforge/internal/testpostgres"
)

func TestFinishRejectsStaleAndExpiredOwners(t *testing.T) {
	pool := testpostgres.New(t)
	store := New(pool, 5*time.Second)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	job := enqueueAndClaim(t, ctx, store)
	const other = "2e0c7469-660b-40bc-a3c4-cc8685a602b0"

	for _, owner := range []queue.Owner{
		{WorkerID: other, Token: job.Lease.Token},
		{WorkerID: job.Lease.WorkerID, Token: other},
	} {
		if _, err := store.Finish(ctx, job.ID, owner, queue.Completion{}); !errors.Is(err, queue.ErrLostLease) {
			t.Fatalf("stale owner returned %v", err)
		}
	}
	if _, err := pool.Exec(ctx, `UPDATE taskforge.jobs SET lease_expires_at = statement_timestamp()
		WHERE id = $1::text::uuid`, job.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Finish(ctx, job.ID, job.Lease.Owner, queue.Completion{}); !errors.Is(err, queue.ErrLostLease) {
		t.Fatalf("expired owner returned %v", err)
	}
	running, err := store.Get(ctx, job.ID)
	if err != nil || running.Status != queue.Running || running.CompletedAt != nil || running.Lease == nil {
		t.Fatalf("stale completion changed the job: %+v, error=%v", running, err)
	}
}

func TestFinishTransitionsAndClosesAttempt(t *testing.T) {
	pool := testpostgres.New(t)
	store := New(pool, 5*time.Second)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()

	for _, tt := range []struct {
		name   string
		output queue.Completion
		status queue.Status
	}{
		{"success", queue.Completion{Result: []byte(`{"finished":true}`)}, queue.Succeeded},
		{"failure", queue.Completion{ErrorSummary: "handler failed"}, queue.DeadLetter},
	} {
		t.Run(tt.name, func(t *testing.T) {
			job := enqueueAndClaim(t, ctx, store)
			got, err := store.Finish(ctx, job.ID, job.Lease.Owner, tt.output)
			if err != nil || got.Status != tt.status || got.Lease != nil || got.CompletedAt == nil ||
				(got.Result != nil) != (tt.output.Result != nil) {
				t.Fatalf("unexpected finished job: %+v, error=%v", got, err)
			}
			var outcome queue.AttemptOutcome
			var finishedAt *time.Time
			var summary *string
			err = pool.QueryRow(ctx, `SELECT outcome, finished_at, error_summary FROM taskforge.job_attempts
				WHERE job_id = $1::text::uuid AND attempt_number = 1`, job.ID).Scan(&outcome, &finishedAt, &summary)
			if err != nil || outcome != queue.AttemptOutcome(tt.status) || finishedAt == nil ||
				!finishedAt.Equal(*got.CompletedAt) || (summary == nil) != (got.LastError == nil) {
				t.Fatalf("unexpected attempt outcome=%s, finished_at=%v, summary=%v, error=%v", outcome, finishedAt, summary, err)
			}
			if summary != nil && *summary != tt.output.ErrorSummary {
				t.Fatalf("attempt error summary = %q, want %q", *summary, tt.output.ErrorSummary)
			}
			if _, err := store.Finish(ctx, job.ID, job.Lease.Owner, tt.output); !errors.Is(err, queue.ErrLostLease) {
				t.Fatalf("finishing twice returned %v", err)
			}
		})
	}
}

func TestFinishRollsBackOnAttemptUpdateFailure(t *testing.T) {
	pool := testpostgres.New(t)
	store := New(pool, 5*time.Second)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	job := enqueueAndClaim(t, ctx, store)
	if _, err := pool.Exec(ctx, `ALTER TABLE taskforge.job_attempts
		ADD CONSTRAINT induced_finish_failure CHECK (outcome = 'running')`); err != nil {
		t.Fatal(err)
	}
	_, err := store.Finish(ctx, job.ID, job.Lease.Owner, queue.Completion{})
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.ConstraintName != "induced_finish_failure" {
		t.Fatalf("expected attempt update failure, got %v", err)
	}
	got, err := store.Get(ctx, job.ID)
	if err != nil || got.Status != queue.Running || got.Lease == nil || got.Lease.Owner != job.Lease.Owner {
		t.Fatalf("job changed after failed finalization: %+v, error=%v", got, err)
	}
}

func enqueueAndClaim(t *testing.T, ctx context.Context, store *Store) queue.Job {
	t.Helper()

	enqueued, _, err := store.Enqueue(ctx, queue.Submission{Type: "report", Payload: []byte(`{}`)})
	if err != nil {
		t.Fatal(err)
	}
	job, claimed, err := store.Claim(ctx, []string{"default"}, testWorkerID, time.Minute)
	if err != nil || !claimed || job.ID != enqueued.ID || job.Lease == nil {
		t.Fatalf("claim returned job=%s, claimed=%t, error=%v", job.ID, claimed, err)
	}
	return job
}
