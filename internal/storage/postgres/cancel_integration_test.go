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

func TestCancelPendingAndRunningIsIdempotent(t *testing.T) {
	pool := testpostgres.New(t)
	store := New(pool, 5*time.Second)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()

	pending, _, err := store.Enqueue(ctx, queue.Submission{Type: "report", Payload: []byte(`{}`)})
	if err != nil {
		t.Fatal(err)
	}
	closed, err := store.Cancel(ctx, pending.ID)
	if err != nil || closed.Status != queue.Cancelled || closed.CompletedAt == nil ||
		closed.CancelRequestedAt == nil || closed.Attempts != 0 {
		t.Fatalf("pending cancellation returned %+v, error=%v", closed, err)
	}
	repeated, err := store.Cancel(ctx, pending.ID)
	if err != nil || repeated.CompletedAt == nil || !repeated.CompletedAt.Equal(*closed.CompletedAt) {
		t.Fatalf("repeated cancellation returned %+v, error=%v", repeated, err)
	}

	running := enqueueAndClaim(t, ctx, store)
	requested, err := store.Cancel(ctx, running.ID)
	if err != nil || requested.Status != queue.Running || requested.Lease == nil ||
		requested.CancelRequestedAt == nil || requested.CompletedAt != nil {
		t.Fatalf("running cancellation returned %+v, error=%v", requested, err)
	}
	repeated, err = store.Cancel(ctx, running.ID)
	if err != nil || repeated.CancelRequestedAt == nil || !repeated.CancelRequestedAt.Equal(*requested.CancelRequestedAt) {
		t.Fatalf("repeat running cancellation returned %+v, error=%v", repeated, err)
	}
	stale := running.Lease.Owner
	stale.Token = "2e0c7469-660b-40bc-a3c4-cc8685a602b0"
	if _, err := store.Finish(ctx, running.ID, stale, queue.Completion{}); !errors.Is(err, queue.ErrLostLease) {
		t.Fatalf("stale acknowledgement returned %v", err)
	}
	closed, err = store.Finish(ctx, running.ID, running.Lease.Owner, queue.Completion{Result: []byte(`{"late":true}`)})
	if err != nil || closed.Status != queue.Cancelled || closed.Lease != nil || closed.Result != nil {
		t.Fatalf("cancelled completion stored a result or lease: %+v, error=%v", closed, err)
	}

	if _, err := store.Cancel(ctx, "00000000-0000-0000-0000-000000000000"); !errors.Is(err, queue.ErrNotFound) {
		t.Fatalf("missing cancellation target returned %v", err)
	}
}

func TestCancelAndFinishRaceHasOneTerminalOutcome(t *testing.T) {
	pool := testpostgres.New(t)
	store := New(pool, 5*time.Second)
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()

	type result struct {
		job queue.Job
		err error
	}
	for range 12 {
		job := enqueueAndClaim(t, ctx, store)
		start := make(chan struct{})
		cancelled, finished := make(chan result, 1), make(chan result, 1)
		go func() {
			<-start
			got, err := store.Cancel(ctx, job.ID)
			cancelled <- result{got, err}
		}()
		go func() {
			<-start
			got, err := store.Finish(ctx, job.ID, job.Lease.Owner, queue.Completion{Result: []byte(`{"ok":true}`)})
			finished <- result{got, err}
		}()
		close(start)
		afterCancel, afterFinish := <-cancelled, <-finished
		if afterFinish.err != nil {
			t.Fatal(afterFinish.err)
		}
		switch afterFinish.job.Status {
		case queue.Succeeded:
			if !errors.Is(afterCancel.err, queue.ErrInvalidTransition) || afterFinish.job.Result == nil {
				t.Fatalf("completion won but cancellation returned %v", afterCancel.err)
			}
		case queue.Cancelled:
			if afterCancel.err != nil || afterCancel.job.Status != queue.Running || afterFinish.job.Result != nil {
				t.Fatalf("cancellation won with unexpected transition: %+v", afterCancel)
			}
		default:
			t.Fatalf("race produced status %s", afterFinish.job.Status)
		}
		var outcome queue.AttemptOutcome
		err := pool.QueryRow(ctx, `SELECT outcome FROM taskforge.job_attempts WHERE job_id = $1::text::uuid`, job.ID).Scan(&outcome)
		if err != nil || outcome != queue.AttemptOutcome(afterFinish.job.Status) {
			t.Fatalf("attempt outcome %s differs from job %s, error=%v", outcome, afterFinish.job.Status, err)
		}
	}
}
