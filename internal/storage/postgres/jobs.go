package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"

	"taskforge/internal/queue"
)

// Enqueue stores a job. Repeating a key with matching input returns the existing job.
// The boolean reports whether the call created a new job.
func (s *Store) Enqueue(ctx context.Context, input queue.Submission) (queue.Job, bool, error) {
	submission, err := input.Normalize()
	if err != nil {
		return queue.Job{}, false, err
	}
	var fingerprint *string
	if submission.IdempotencyKey != nil {
		hash, err := submission.Fingerprint()
		if err != nil {
			return queue.Job{}, false, err
		}
		fingerprint = &hash
	}

	ctx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()
	job, err := scanJob(s.pool.QueryRow(ctx, `
		INSERT INTO taskforge.jobs AS j (queue, type, payload, priority, run_at,
			max_attempts, timeout_seconds, idempotency_key, request_fingerprint)
		VALUES ($1, $2, $3, $4, COALESCE($5, statement_timestamp()), $6, $7, $8, $9)
		ON CONFLICT (queue, idempotency_key) WHERE idempotency_key IS NOT NULL DO NOTHING
		RETURNING `+jobColumns+jobContent,
		submission.Queue, submission.Type, submission.Payload, submission.Priority, submission.RunAt,
		submission.MaxAttempts, submission.TimeoutSeconds, submission.IdempotencyKey, fingerprint), true)
	if err == nil {
		return job, true, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) || fingerprint == nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && (pgErr.Code == "22P05" || pgErr.Code == "22003") {
			return queue.Job{}, false, fmt.Errorf("%w: payload contains a value PostgreSQL cannot store", queue.ErrInvalid)
		}
		return queue.Job{}, false, fmt.Errorf("insert job: %w", err)
	}

	// The conflicting insert may have waited for a transaction outside its snapshot.
	job, err = scanJob(s.pool.QueryRow(ctx, `SELECT `+jobColumns+jobContent+`
		FROM taskforge.jobs j
		WHERE j.queue = $1 AND j.idempotency_key = $2 AND j.request_fingerprint = $3`,
		submission.Queue, submission.IdempotencyKey, fingerprint), true)
	if errors.Is(err, pgx.ErrNoRows) {
		return queue.Job{}, false, queue.ErrIdempotencyConflict
	}
	if err != nil {
		return queue.Job{}, false, fmt.Errorf("read existing job: %w", err)
	}
	return job, false, nil
}

// Get returns a job with its stored payload and result.
func (s *Store) Get(ctx context.Context, id string) (queue.Job, error) {
	jobID, err := parseID(id, "job id")
	if err != nil {
		return queue.Job{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()
	job, err := scanJob(s.pool.QueryRow(ctx, `SELECT `+jobColumns+jobContent+`
		FROM taskforge.jobs j WHERE j.id = $1`, jobID), true)
	if errors.Is(err, pgx.ErrNoRows) {
		return queue.Job{}, queue.ErrNotFound
	}
	if err != nil {
		return queue.Job{}, fmt.Errorf("get job: %w", err)
	}
	return job, nil
}

// List returns summaries ordered newest first with a cursor for the next page.
func (s *Store) List(ctx context.Context, filter queue.JobFilter) ([]queue.Job, *queue.JobCursor, error) {
	limit, err := filter.PageSize()
	if err != nil {
		return nil, nil, err
	}
	var beforeTime *time.Time
	var beforeID pgtype.UUID
	if filter.Before != nil {
		beforeTime = &filter.Before.CreatedAt
		beforeID, err = parseID(filter.Before.ID, "cursor job id")
		if err != nil {
			return nil, nil, err
		}
	}

	ctx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()
	rows, err := s.pool.Query(ctx, `SELECT `+jobColumns+`
		FROM taskforge.jobs j
		WHERE ($1 = '' OR j.queue = $1) AND ($2 = '' OR j.status = $2) AND ($3 = '' OR j.type = $3)
			AND ($4::timestamptz IS NULL OR (j.created_at, j.id) < ($4, $5))
		ORDER BY j.created_at DESC, j.id DESC
		LIMIT $6`, filter.Queue, filter.Status, filter.Type, beforeTime, beforeID, limit+1)
	if err != nil {
		return nil, nil, fmt.Errorf("query jobs: %w", err)
	}
	defer rows.Close()

	jobs := make([]queue.Job, 0, limit)
	for rows.Next() {
		job, err := scanJob(rows, false)
		if err != nil {
			return nil, nil, fmt.Errorf("scan job summary: %w", err)
		}
		jobs = append(jobs, job)
	}
	if err := rows.Err(); err != nil {
		return nil, nil, fmt.Errorf("list jobs: %w", err)
	}
	if len(jobs) > limit {
		last := jobs[limit-1]
		return jobs[:limit:limit], &queue.JobCursor{CreatedAt: last.CreatedAt, ID: last.ID}, nil
	}
	return jobs, nil, nil
}
