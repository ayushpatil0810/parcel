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

func TestReplayConcurrentIdempotencyAndLineage(t *testing.T) {
	pool := testpostgres.New(t)
	store := New(pool, 5*time.Second)
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()

	key := "report-retry"
	input := queue.Submission{Type: "report", Payload: []byte(`{"id":7}`), IdempotencyKey: &key}
	original, _, err := store.Enqueue(ctx, input)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := store.Replay(ctx, original.ID, key); !errors.Is(err, queue.ErrInvalidTransition) {
		t.Fatalf("pending replay returned %v", err)
	}
	claimed, ok, err := store.Claim(ctx, []string{"default"}, testWorkerID, time.Minute)
	if err != nil || !ok || claimed.Lease == nil {
		t.Fatalf("claim before replay, claimed=%t, error=%v", ok, err)
	}
	source, err := store.Finish(ctx, original.ID, claimed.Lease.Owner, queue.Completion{ErrorSummary: "permanent error"})
	if err != nil || source.Status != queue.DeadLetter {
		t.Fatalf("source terminal transition = %+v, error=%v", source, err)
	}

	type result struct {
		job     queue.Job
		created bool
		err     error
	}
	const clients = 20
	start := make(chan struct{})
	results := make(chan result, clients)
	for range clients {
		go func() {
			<-start
			job, created, err := store.Replay(ctx, source.ID, key)
			results <- result{job, created, err}
		}()
	}
	close(start)
	createdCount, replayID := 0, ""
	for range clients {
		got := <-results
		if got.err != nil {
			t.Fatal(got.err)
		}
		if got.created {
			createdCount++
		}
		if replayID == "" {
			replayID = got.job.ID
		}
		if got.job.ID != replayID || replayID == source.ID || got.job.ReplayOf == nil ||
			*got.job.ReplayOf != source.ID || got.job.Status != queue.Pending || got.job.Attempts != 0 ||
			got.job.RunAt != got.job.CreatedAt || string(got.job.Payload) != string(source.Payload) ||
			got.job.MaxAttempts != source.MaxAttempts || got.job.Priority != source.Priority {
			t.Fatalf("unexpected replay: %+v", got.job)
		}
	}
	if createdCount != 1 {
		t.Fatalf("created %d replays, want 1", createdCount)
	}
	originalAgain, created, err := store.Enqueue(ctx, input)
	if err != nil || created || originalAgain.ID != source.ID || originalAgain.Status != queue.DeadLetter {
		t.Fatalf("replay changed the original key scope, created=%t, error=%v", created, err)
	}
	var count int
	err = pool.QueryRow(ctx, `SELECT count(*) FROM taskforge.job_attempts
		WHERE job_id = $1::text::uuid AND outcome = 'dead_letter'`, source.ID).Scan(&count)
	if err != nil || count != 1 {
		t.Fatalf("original history count=%d, error=%v", count, err)
	}
	if _, _, err := store.Replay(ctx, source.ID, ""); !errors.Is(err, queue.ErrInvalid) {
		t.Fatalf("missing replay key returned %v", err)
	}
	if _, _, err := store.Replay(ctx, "00000000-0000-0000-0000-000000000000", key); !errors.Is(err, queue.ErrNotFound) {
		t.Fatalf("unknown replay source returned %v", err)
	}
}
