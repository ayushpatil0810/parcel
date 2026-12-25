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

type leaseKey struct {
	job, worker, token pgtype.UUID
}

func parseLeaseKey(id string, owner queue.Owner) (leaseKey, error) {
	job, err := parseID(id, "job id")
	if err != nil {
		return leaseKey{}, err
	}
	worker, err := parseID(owner.WorkerID, "worker id")
	if err != nil {
		return leaseKey{}, err
	}
	token, err := parseID(owner.Token, "lease token")
	if err != nil {
		return leaseKey{}, err
	}
	return leaseKey{job: job, worker: worker, token: token}, nil
}

// lockRunningJob takes the row lock before callers evaluate lease expiry.
func lockRunningJob(ctx context.Context, tx pgx.Tx, key leaseKey) error {
	var locked bool
	err := tx.QueryRow(ctx, `SELECT true FROM taskforge.jobs
		WHERE id = $1 AND status = 'running' AND worker_id = $2 AND lease_token = $3
		FOR UPDATE`, key.job, key.worker, key.token).Scan(&locked)
	if errors.Is(err, pgx.ErrNoRows) {
		return queue.ErrLostLease
	}
	if err != nil {
		return fmt.Errorf("lock running job: %w", err)
	}
	return nil
}

// Renew extends a live lease and reports whether the job has a cancellation request.
func (s *Store) Renew(ctx context.Context, id string, owner queue.Owner, ttl time.Duration) (bool, error) {
	key, err := parseLeaseKey(id, owner)
	if err != nil {
		return false, err
	}
	interval, err := leaseInterval(ttl)
	if err != nil {
		return false, err
	}
	ctx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()

	var requested bool
	err = pgx.BeginTxFunc(ctx, s.pool, pgx.TxOptions{IsoLevel: pgx.ReadCommitted}, func(tx pgx.Tx) error {
		if err := lockRunningJob(ctx, tx, key); err != nil {
			return err
		}
		err := tx.QueryRow(ctx, `UPDATE taskforge.jobs SET
			lease_expires_at = statement_timestamp() + $4::interval, updated_at = statement_timestamp()
			WHERE id = $1 AND status = 'running' AND worker_id = $2 AND lease_token = $3
				AND lease_expires_at > statement_timestamp()
			RETURNING cancel_requested_at IS NOT NULL`, key.job, key.worker, key.token, interval).Scan(&requested)
		if errors.Is(err, pgx.ErrNoRows) {
			return queue.ErrLostLease
		}
		return err
	})
	if err != nil {
		return false, fmt.Errorf("renew job lease: %w", err)
	}
	return requested, nil
}

func leaseInterval(ttl time.Duration) (pgtype.Interval, error) {
	if ttl < time.Microsecond || ttl > time.Hour {
		return pgtype.Interval{}, fmt.Errorf("%w: lease duration must be between 1 microsecond and 1 hour", queue.ErrInvalid)
	}
	return pgtype.Interval{Microseconds: ttl.Microseconds(), Valid: true}, nil
}
