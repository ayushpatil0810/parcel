//go:build integration

package postgres

import (
	"context"
	"slices"
	"testing"
	"time"

	"taskforge/internal/testpostgres"
)

func TestHeartbeatPreservesWorkerIdentityAndStartTime(t *testing.T) {
	pool := testpostgres.New(t)
	store := New(pool, 5*time.Second)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	queues := []string{"default", "reports"}

	if err := store.Heartbeat(ctx, testWorkerID, queues, 4); err != nil {
		t.Fatal(err)
	}
	var start, older time.Time
	err := pool.QueryRow(ctx, `UPDATE taskforge.workers SET last_seen_at = statement_timestamp() - interval '1 hour'
		WHERE id = $1::text::uuid RETURNING started_at, last_seen_at`, testWorkerID).Scan(&start, &older)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Heartbeat(ctx, testWorkerID, queues, 4); err != nil {
		t.Fatal(err)
	}
	var started, seen time.Time
	var gotQueues []string
	var concurrency int
	err = pool.QueryRow(ctx, `SELECT started_at, last_seen_at, queues, concurrency FROM taskforge.workers
		WHERE id = $1::text::uuid`, testWorkerID).Scan(&started, &seen, &gotQueues, &concurrency)
	if err != nil || !started.Equal(start) || !seen.After(older) || concurrency != 4 || !slices.Equal(gotQueues, queues) {
		t.Fatalf("worker row start=%v, seen=%v, queues=%v, concurrency=%d, error=%v", started, seen, gotQueues, concurrency, err)
	}
}
