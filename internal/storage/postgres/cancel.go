package postgres

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"taskforge/internal/queue"
)

// Cancel immediately closes a pending job or records a cancellation request on a running job.
// Repeating a cancellation preserves the existing request and completion timestamps.
func (s *Store) Cancel(ctx context.Context, id string) (queue.Job, error) {
	jobID, err := parseID(id, "job id")
	if err != nil {
		return queue.Job{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()

	var cancelled queue.Job
	err = pgx.BeginTxFunc(ctx, s.pool, pgx.TxOptions{IsoLevel: pgx.ReadCommitted}, func(tx pgx.Tx) error {
		job, err := scanJob(tx.QueryRow(ctx, `SELECT `+jobColumns+jobContent+`
			FROM taskforge.jobs j WHERE j.id = $1 FOR UPDATE`, jobID), true)
		if errors.Is(err, pgx.ErrNoRows) {
			return queue.ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("lock job for cancellation: %w", err)
		}
		switch job.Status {
		case queue.Cancelled:
			cancelled = job
			return nil
		case queue.Running, queue.Pending:
			if job.CancelRequestedAt != nil {
				cancelled = job
				return nil
			}
		default:
			return queue.ErrInvalidTransition
		}

		cancelled, err = scanJob(tx.QueryRow(ctx, `UPDATE taskforge.jobs j
			SET status = CASE WHEN j.status = 'pending' THEN 'cancelled' ELSE j.status END,
				cancel_requested_at = statement_timestamp(), updated_at = statement_timestamp(),
				completed_at = CASE WHEN j.status = 'pending' THEN statement_timestamp() END
			WHERE j.id = $1
			RETURNING `+jobColumns+jobContent, jobID), true)
		return err
	})
	if err != nil {
		return queue.Job{}, fmt.Errorf("cancel job: %w", err)
	}
	return cancelled, nil
}
