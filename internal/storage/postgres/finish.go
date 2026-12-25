package postgres

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"taskforge/internal/queue"
)

// Finish atomically closes the running job and its attempt while the lease is live.
// A committed cancellation request takes precedence over handler output.
func (s *Store) Finish(ctx context.Context, id string, owner queue.Owner, output queue.Completion) (queue.Job, error) {
	output, err := output.Normalize()
	if err != nil {
		return queue.Job{}, err
	}
	jobID, err := parseID(id, "job id")
	if err != nil {
		return queue.Job{}, err
	}
	worker, err := parseID(owner.WorkerID, "worker id")
	if err != nil {
		return queue.Job{}, err
	}
	token, err := parseID(owner.Token, "lease token")
	if err != nil {
		return queue.Job{}, err
	}
	status := queue.Succeeded
	if output.ErrorSummary != "" {
		status = queue.DeadLetter
	}

	ctx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()
	var finished queue.Job
	err = pgx.BeginTxFunc(ctx, s.pool, pgx.TxOptions{IsoLevel: pgx.ReadCommitted}, func(tx pgx.Tx) error {
		// Check expiry in a new statement after any wait for the row lock.
		var locked bool
		err := tx.QueryRow(ctx, `SELECT true FROM taskforge.jobs
			WHERE id = $1 AND status = 'running' AND worker_id = $2 AND lease_token = $3
			FOR UPDATE`, jobID, worker, token).Scan(&locked)
		if errors.Is(err, pgx.ErrNoRows) {
			return queue.ErrLostLease
		}
		if err != nil {
			return fmt.Errorf("lock running job: %w", err)
		}

		job, err := scanJob(tx.QueryRow(ctx, `
			UPDATE taskforge.jobs j
			SET status = CASE WHEN cancel_requested_at IS NOT NULL THEN 'cancelled' ELSE $4 END,
				result = CASE WHEN cancel_requested_at IS NULL THEN $5::jsonb END,
				last_error = CASE WHEN cancel_requested_at IS NULL THEN NULLIF($6, '') END,
				lease_token = NULL, worker_id = NULL, lease_expires_at = NULL,
				completed_at = statement_timestamp(), updated_at = statement_timestamp()
			WHERE j.id = $1 AND j.status = 'running' AND j.worker_id = $2 AND j.lease_token = $3
				AND j.lease_expires_at > statement_timestamp()
			RETURNING `+jobColumns+jobContent, jobID, worker, token, status, output.Result, output.ErrorSummary), true)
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

		tag, err := tx.Exec(ctx, `UPDATE taskforge.job_attempts
			SET outcome = $5, finished_at = $6, error_summary = $7
			WHERE job_id = $1 AND worker_id = $2 AND lease_token = $3
				AND attempt_number = $4 AND outcome = 'running'`,
			jobID, worker, token, job.Attempts, job.Status, job.CompletedAt, job.LastError)
		if err != nil {
			return fmt.Errorf("close running attempt: %w", err)
		}
		if tag.RowsAffected() != 1 {
			return errors.New("running job has no matching attempt to close")
		}
		finished = job
		return nil
	})
	if err != nil {
		return queue.Job{}, fmt.Errorf("finish job: %w", err)
	}
	return finished, nil
}
