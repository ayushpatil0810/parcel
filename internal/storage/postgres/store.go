// Package postgres implements the durable queue using PostgreSQL.
package postgres

import (
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"taskforge/internal/queue"
)

// Store uses a caller-owned PostgreSQL pool and bounds each operation.
type Store struct {
	pool    *pgxpool.Pool
	timeout time.Duration
}

// New creates a Store with a positive timeout for each operation.
func New(pool *pgxpool.Pool, timeout time.Duration) *Store {
	return &Store{pool: pool, timeout: timeout}
}

const jobColumns = `j.id::text, j.queue, j.type, j.status, j.priority, j.run_at,
	j.attempts, j.max_attempts, j.timeout_seconds, j.worker_id::text, j.lease_token::text,
	j.lease_expires_at, j.cancel_requested_at, j.last_error, j.created_at, j.updated_at,
	j.completed_at, j.replay_of::text`

const jobContent = `, j.payload, j.result`

func scanJob(row pgx.Row, includeContent bool) (queue.Job, error) {
	var job queue.Job
	var workerID, token *string
	var expiresAt *time.Time
	fields := []any{
		&job.ID, &job.Queue, &job.Type, &job.Status, &job.Priority, &job.RunAt,
		&job.Attempts, &job.MaxAttempts, &job.TimeoutSeconds, &workerID, &token,
		&expiresAt, &job.CancelRequestedAt, &job.LastError, &job.CreatedAt, &job.UpdatedAt,
		&job.CompletedAt, &job.ReplayOf,
	}
	if includeContent {
		fields = append(fields, &job.Payload, &job.Result)
	}
	if err := row.Scan(fields...); err != nil {
		return queue.Job{}, err
	}
	if token != nil {
		job.Lease = &queue.Lease{
			Owner:     queue.Owner{WorkerID: *workerID, Token: *token},
			ExpiresAt: expiresAt.UTC(),
		}
	}
	job.RunAt = job.RunAt.UTC()
	job.CreatedAt = job.CreatedAt.UTC()
	job.UpdatedAt = job.UpdatedAt.UTC()
	job.CancelRequestedAt = optionalUTC(job.CancelRequestedAt)
	job.CompletedAt = optionalUTC(job.CompletedAt)
	return job, nil
}

func optionalUTC(value *time.Time) *time.Time {
	if value == nil {
		return nil
	}
	utc := value.UTC()
	return &utc
}

func parseID(value, field string) (pgtype.UUID, error) {
	var id pgtype.UUID
	if err := id.Scan(value); err != nil {
		return pgtype.UUID{}, fmt.Errorf("%w: %s must be a UUID", queue.ErrInvalid, field)
	}
	return id, nil
}
