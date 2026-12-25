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

// Finish atomically transitions the running job and closes its attempt while the lease is live.
// A committed cancellation request takes precedence over handler output.
func (s *Store) Finish(ctx context.Context, id string, owner queue.Owner, output queue.Completion) (queue.Job, error) {
	output, err := output.Normalize()
	if err != nil {
		return queue.Job{}, err
	}
	key, err := parseLeaseKey(id, owner)
	if err != nil {
		return queue.Job{}, err
	}
	status := queue.Succeeded
	if output.ErrorSummary != "" {
		status = queue.DeadLetter
	}
	delay := pgtype.Interval{Valid: true, Microseconds: output.RetryDelay.Microseconds()}

	ctx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()
	var finished queue.Job
	err = pgx.BeginTxFunc(ctx, s.pool, pgx.TxOptions{IsoLevel: pgx.ReadCommitted}, func(tx pgx.Tx) error {
		if err := lockRunningJob(ctx, tx, key); err != nil {
			return err
		}

		job, err := scanJob(tx.QueryRow(ctx, `
			WITH transition AS (
				SELECT id, CASE
					WHEN cancel_requested_at IS NOT NULL THEN 'cancelled'
					WHEN $7::interval > interval '0' AND attempts < max_attempts THEN 'pending'
					ELSE $4 END AS next_status
				FROM taskforge.jobs
				WHERE id = $1 AND status = 'running' AND worker_id = $2 AND lease_token = $3
					AND lease_expires_at > statement_timestamp()
			)
			UPDATE taskforge.jobs j
			SET status = t.next_status,
				run_at = CASE WHEN t.next_status = 'pending' THEN statement_timestamp() + $7::interval ELSE j.run_at END,
				result = CASE WHEN t.next_status = 'succeeded' THEN $5::jsonb END,
				last_error = CASE WHEN t.next_status <> 'cancelled' THEN NULLIF($6, '') END,
				lease_token = NULL, worker_id = NULL, lease_expires_at = NULL,
				completed_at = CASE WHEN t.next_status <> 'pending' THEN statement_timestamp() END,
				updated_at = statement_timestamp()
			FROM transition t WHERE j.id = t.id
			RETURNING `+jobColumns+jobContent, key.job, key.worker, key.token, status, output.Result, output.ErrorSummary, delay), true)
		if errors.Is(err, pgx.ErrNoRows) {
			return queue.ErrLostLease
		}
		if err != nil {
			var pgErr *pgconn.PgError
			if errors.As(err, &pgErr) && (pgErr.Code == "22P05" || pgErr.Code == "22003") {
				return fmt.Errorf("%w: result contains a value PostgreSQL cannot store", queue.ErrInvalid)
			}
			return fmt.Errorf("update running job: %w", err)
		}

		outcome := queue.AttemptOutcome(job.Status)
		if job.Status == queue.Pending {
			outcome = queue.AttemptRetry
		}
		if err := closeAttempt(ctx, tx, key, job.Attempts, job.UpdatedAt, outcome, job.LastError); err != nil {
			return err
		}
		finished = job
		return nil
	})
	if err != nil {
		return queue.Job{}, fmt.Errorf("finish job: %w", err)
	}
	return finished, nil
}

func closeAttempt(ctx context.Context, tx pgx.Tx, key leaseKey, attempt int, finishedAt time.Time, outcome queue.AttemptOutcome, summary *string) error {
	tag, err := tx.Exec(ctx, `UPDATE taskforge.job_attempts
		SET outcome = $5, finished_at = $6, error_summary = $7
		WHERE job_id = $1 AND worker_id = $2 AND lease_token = $3
			AND attempt_number = $4 AND outcome = 'running'`,
		key.job, key.worker, key.token, attempt, outcome, finishedAt, summary)
	if err != nil {
		return fmt.Errorf("close running attempt: %w", err)
	}
	if tag.RowsAffected() != 1 {
		return errors.New("running job has no matching attempt to close")
	}
	return nil
}
