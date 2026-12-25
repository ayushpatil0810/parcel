package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"taskforge/internal/queue"
)

// Claim assigns one due job to a free worker slot and records its attempt.
// The boolean is false when no eligible row was available.
func (s *Store) Claim(ctx context.Context, queues []string, workerID string, ttl time.Duration) (queue.Job, bool, error) {
	if len(queues) == 0 || len(queues) > 64 {
		return queue.Job{}, false, fmt.Errorf("%w: a worker must select between 1 and 64 queues", queue.ErrInvalid)
	}
	for _, name := range queues {
		if !queue.ValidName(name) {
			return queue.Job{}, false, fmt.Errorf("%w: invalid queue name", queue.ErrInvalid)
		}
	}
	worker, err := parseID(workerID, "worker id")
	if err != nil {
		return queue.Job{}, false, err
	}
	interval, err := leaseInterval(ttl)
	if err != nil {
		return queue.Job{}, false, err
	}

	ctx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()
	job, err := scanJob(s.pool.QueryRow(ctx, `
		WITH candidate AS (
			SELECT id FROM taskforge.jobs
			WHERE status = 'pending'
				AND queue = ANY($1::text[])
				AND run_at <= statement_timestamp()
				AND attempts < max_attempts
				AND cancel_requested_at IS NULL
			ORDER BY priority DESC, run_at, created_at, id
			LIMIT 1 FOR UPDATE SKIP LOCKED
		), claimed AS (
			UPDATE taskforge.jobs j
			SET status = 'running', attempts = j.attempts + 1,
				lease_token = gen_random_uuid(), worker_id = $2,
				lease_expires_at = statement_timestamp() + $3::interval,
				updated_at = statement_timestamp()
			FROM candidate c WHERE j.id = c.id
			RETURNING j.*
		), recorded AS (
			INSERT INTO taskforge.job_attempts (job_id, attempt_number, lease_token, worker_id)
			SELECT id, attempts, lease_token, worker_id FROM claimed
			RETURNING job_id
		)
		SELECT `+jobColumns+jobContent+`
		FROM claimed j JOIN recorded a ON j.id = a.job_id`, queues, worker, interval), true)
	if errors.Is(err, pgx.ErrNoRows) {
		return queue.Job{}, false, nil
	}
	if err != nil {
		return queue.Job{}, false, fmt.Errorf("claim due job: %w", err)
	}
	return job, true, nil
}

func leaseInterval(ttl time.Duration) (pgtype.Interval, error) {
	if ttl < time.Microsecond || ttl > time.Hour {
		return pgtype.Interval{}, fmt.Errorf("%w: lease duration must be between 1 microsecond and 1 hour", queue.ErrInvalid)
	}
	return pgtype.Interval{Microseconds: ttl.Microseconds(), Valid: true}, nil
}
