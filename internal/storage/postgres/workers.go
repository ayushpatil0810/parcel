package postgres

import (
	"context"
	"fmt"

	"taskforge/internal/queue"
)

// Heartbeat registers a process on its first call and updates its liveness thereafter.
func (s *Store) Heartbeat(ctx context.Context, id string, queues []string, concurrency int) error {
	workerID, err := parseID(id, "worker id")
	if err != nil {
		return err
	}
	if err := queue.ValidateWorkerQueues(queues); err != nil {
		return err
	}
	if concurrency < 1 || concurrency > queue.MaxWorkerConcurrency {
		return fmt.Errorf("%w: worker concurrency must be between 1 and %d", queue.ErrInvalid, queue.MaxWorkerConcurrency)
	}
	ctx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()

	_, err = s.pool.Exec(ctx, `INSERT INTO taskforge.workers AS w (id, queues, concurrency)
		VALUES ($1, $2, $3)
		ON CONFLICT (id) DO UPDATE SET last_seen_at = GREATEST(w.last_seen_at, EXCLUDED.last_seen_at)`,
		workerID, queues, concurrency)
	if err != nil {
		return fmt.Errorf("record worker heartbeat: %w", err)
	}
	return nil
}
