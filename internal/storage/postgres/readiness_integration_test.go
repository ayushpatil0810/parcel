//go:build integration

package postgres

import (
	"testing"
	"time"

	"taskforge/internal/queue"
	"taskforge/internal/testpostgres"
	"taskforge/migrations"
)

func TestCheckSchemaRequiresCompatibleMigrationVersion(t *testing.T) {
	pool := testpostgres.New(t)
	store := New(pool, 5*time.Second)
	if err := store.CheckSchema(t.Context(), migrations.SchemaVersion); err != nil {
		t.Fatal(err)
	}
	if err := store.CheckSchema(t.Context(), migrations.SchemaVersion+1); err == nil {
		t.Fatal("readiness accepted an incompatible migration version")
	}
	pool.Close()
	if err := store.CheckSchema(t.Context(), migrations.SchemaVersion); err == nil {
		t.Fatal("readiness accepted an unavailable PostgreSQL pool")
	}
}

func TestBacklogCountsDueAndFutureJobs(t *testing.T) {
	pool := testpostgres.New(t)
	store := New(pool, 5*time.Second)
	_, err := pool.Exec(t.Context(), `INSERT INTO taskforge.jobs (type, payload, run_at) VALUES
		('report', '{}', statement_timestamp() - interval '1 hour'),
		('report', '{}', statement_timestamp() + interval '1 hour')`)
	if err != nil {
		t.Fatal(err)
	}
	backlog, err := store.Backlog(t.Context())
	if err != nil || backlog.Counts[queue.Pending] != 2 || backlog.OldestDueAgeSeconds < 3600 || backlog.OldestDueAgeSeconds > 3610 {
		t.Fatalf("unexpected backlog %+v, error=%v", backlog, err)
	}
}
