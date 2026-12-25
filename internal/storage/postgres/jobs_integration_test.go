//go:build integration

package postgres

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"taskforge/internal/queue"
	"taskforge/internal/testpostgres"
)

func TestEnqueueConcurrentIdempotency(t *testing.T) {
	pool := testpostgres.New(t)
	store := New(pool, 10*time.Second)
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()

	key := "batch-3"
	input := queue.Submission{Type: "report", Payload: []byte(`{"b":2,"a":1}`), IdempotencyKey: &key}
	type submissionResult struct {
		job     queue.Job
		created bool
		err     error
	}
	const clients = 24
	start := make(chan struct{})
	results := make(chan submissionResult, clients)
	for range clients {
		go func() {
			<-start
			job, created, err := store.Enqueue(ctx, input)
			results <- submissionResult{job, created, err}
		}()
	}
	close(start)

	var id string
	createdCount := 0
	for range clients {
		got := <-results
		if got.err != nil {
			t.Fatal(got.err)
		}
		if got.created {
			createdCount++
		}
		if id == "" {
			id = got.job.ID
		} else if id != got.job.ID {
			t.Fatalf("different IDs for the same key: %s and %s", id, got.job.ID)
		}
	}
	if createdCount != 1 {
		t.Fatalf("created %d jobs, want 1", createdCount)
	}
	var rows int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM taskforge.jobs`).Scan(&rows); err != nil || rows != 1 {
		t.Fatalf("job count = %d, error = %v", rows, err)
	}

	priority, attempts, timeout := 5, 3, 60
	input.Queue, input.Payload = "default", []byte(`{ "a": 1, "b": 2 }`)
	input.Priority, input.MaxAttempts, input.TimeoutSeconds = &priority, &attempts, &timeout
	repeated, created, err := store.Enqueue(ctx, input)
	if err != nil || created || repeated.ID != id {
		t.Fatalf("canonical repeat returned %s, created=%t, error=%v", repeated.ID, created, err)
	}
	input.Payload = []byte(`{"a":3}`)
	if _, _, err := store.Enqueue(ctx, input); !errors.Is(err, queue.ErrIdempotencyConflict) {
		t.Fatalf("mismatched repeat returned %v", err)
	}
	input.Queue = "reports"
	if job, created, err := store.Enqueue(ctx, input); err != nil || !created || job.ID == id {
		t.Fatalf("queue-scoped key returned %s, created=%t, error=%v", job.ID, created, err)
	}
}

func TestEnqueueGetAndList(t *testing.T) {
	pool := testpostgres.New(t)
	store := New(pool, 10*time.Second)
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()

	input := queue.Submission{Queue: "reports", Type: "report", Payload: []byte(`{"report":true}`)}
	var ids []string
	for range 3 {
		job, created, err := store.Enqueue(ctx, input)
		if err != nil || !created {
			t.Fatalf("enqueue without key returned created=%t, error=%v", created, err)
		}
		ids = append(ids, job.ID)
		if job.Status != queue.Pending || job.Attempts != 0 || job.CreatedAt != job.RunAt {
			t.Fatalf("unexpected pending job: %+v", job)
		}
	}
	if _, _, err := store.Enqueue(ctx, queue.Submission{Type: "other", Payload: []byte(`{}`)}); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE taskforge.jobs SET created_at = statement_timestamp()`); err != nil {
		t.Fatal(err)
	}
	slices.Sort(ids)
	slices.Reverse(ids)

	filter := queue.JobFilter{Queue: "reports", Type: "report", Status: queue.Pending, Limit: 2}
	page, next, err := store.List(ctx, filter)
	if err != nil || next == nil || len(page) != 2 {
		t.Fatalf("first page length=%d, next=%v, error=%v", len(page), next, err)
	}
	for i, job := range page {
		if job.ID != ids[i] || job.Payload != nil || job.Result != nil {
			t.Fatalf("unexpected job summary: %+v", job)
		}
	}
	filter.Before = next
	page, next, err = store.List(ctx, filter)
	if err != nil || next != nil || len(page) != 1 || page[0].ID != ids[2] {
		t.Fatalf("unexpected second page length=%d, next=%v, error=%v", len(page), next, err)
	}
	got, err := store.Get(ctx, ids[0])
	if err != nil || len(got.Payload) == 0 || got.ID != ids[0] {
		t.Fatalf("get job returned %s, error = %v", got.ID, err)
	}
	if _, err := store.Get(ctx, "00000000-0000-0000-0000-000000000000"); !errors.Is(err, queue.ErrNotFound) {
		t.Fatalf("missing job returned %v", err)
	}
}
