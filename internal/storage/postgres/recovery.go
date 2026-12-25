package postgres

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"taskforge/internal/queue"
	"taskforge/internal/retry"
)

type expiredAttempt struct {
	key             leaseKey
	number          int
	budget          int
	cancelRequested bool
}

// Recover closes a bounded batch of expired attempts and applies the retry policy.
func (s *Store) Recover(ctx context.Context, limit int, policy retry.Policy) (int, error) {
	if limit < 1 || limit > 100 {
		return 0, fmt.Errorf("%w: recovery batch must contain 1 to 100 jobs", queue.ErrInvalid)
	}
	if err := policy.Validate(); err != nil {
		return 0, err
	}
	ctx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()

	recovered := 0
	err := pgx.BeginTxFunc(ctx, s.pool, pgx.TxOptions{IsoLevel: pgx.ReadCommitted}, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT id, worker_id, lease_token, attempts, max_attempts, cancel_requested_at IS NOT NULL
			FROM taskforge.jobs
			WHERE status = 'running' AND lease_expires_at <= statement_timestamp()
			ORDER BY lease_expires_at, id
			LIMIT $1 FOR UPDATE SKIP LOCKED`, limit)
		if err != nil {
			return fmt.Errorf("select expired leases: %w", err)
		}
		expired, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (expiredAttempt, error) {
			var attempt expiredAttempt
			err := row.Scan(&attempt.key.job, &attempt.key.worker, &attempt.key.token,
				&attempt.number, &attempt.budget, &attempt.cancelRequested)
			return attempt, err
		})
		if err != nil {
			return fmt.Errorf("read expired leases: %w", err)
		}
		for _, attempt := range expired {
			ok, err := recoverAttempt(ctx, tx, attempt, policy)
			if err != nil {
				return err
			}
			if ok {
				recovered++
			}
		}
		return nil
	})
	if err != nil {
		return 0, fmt.Errorf("recover expired jobs: %w", err)
	}
	return recovered, nil
}

func recoverAttempt(ctx context.Context, tx pgx.Tx, attempt expiredAttempt, policy retry.Policy) (bool, error) {
	status := queue.DeadLetter
	delay := pgtype.Interval{Valid: true}
	switch {
	case attempt.cancelRequested:
		status = queue.Cancelled
	case attempt.number < attempt.budget:
		status = queue.Pending
		delay.Microseconds = policy.Delay(attempt.number, rand.N[time.Duration]).Microseconds()
	}
	summary := "lease expired"
	var finishedAt time.Time
	err := tx.QueryRow(ctx, `UPDATE taskforge.jobs
		SET status = $4,
			run_at = CASE WHEN $4 = 'pending' THEN statement_timestamp() + $5::interval ELSE run_at END,
			last_error = CASE WHEN $4 <> 'cancelled' THEN $6 END,
			worker_id = NULL, lease_token = NULL, lease_expires_at = NULL,
			updated_at = statement_timestamp(),
			completed_at = CASE WHEN $4 <> 'pending' THEN statement_timestamp() END
		WHERE id = $1 AND status = 'running' AND worker_id = $2 AND lease_token = $3
			AND lease_expires_at <= statement_timestamp()
		RETURNING updated_at`, attempt.key.job, attempt.key.worker, attempt.key.token, status, delay, summary).Scan(&finishedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("transition expired job: %w", err)
	}
	if err := closeAttempt(ctx, tx, attempt.key, attempt.number, finishedAt, queue.AttemptLeaseExpired, &summary); err != nil {
		return false, err
	}
	return true, nil
}
