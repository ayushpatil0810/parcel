package postgres

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"taskforge/internal/queue"
)

// Replay makes a new pending job from a dead-letter job under a separate key scope.
// The boolean reports whether this call created the replay.
func (s *Store) Replay(ctx context.Context, id, key string) (queue.Job, bool, error) {
	sourceID, err := parseID(id, "job id")
	if err != nil {
		return queue.Job{}, false, err
	}
	if err := queue.ValidateIdempotencyKey(key); err != nil {
		return queue.Job{}, false, err
	}
	digest := sha256.Sum256([]byte("replay\x00" + sourceID.String()))
	fingerprint := hex.EncodeToString(digest[:])
	ctx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()

	job, err := scanJob(s.pool.QueryRow(ctx, `INSERT INTO taskforge.jobs AS j
		(queue, type, payload, priority, max_attempts, timeout_seconds, replay_of, replay_request_key, replay_fingerprint)
		SELECT queue, type, payload, priority, max_attempts, timeout_seconds, id, $2, $3
		FROM taskforge.jobs WHERE id = $1 AND status = 'dead_letter'
		ON CONFLICT (replay_of, replay_request_key) WHERE replay_request_key IS NOT NULL DO NOTHING
		RETURNING `+jobColumns+jobContent, sourceID, key, fingerprint), true)
	if err == nil {
		return job, true, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return queue.Job{}, false, fmt.Errorf("insert replay: %w", err)
	}

	var existingID, existingFingerprint string
	err = s.pool.QueryRow(ctx, `SELECT id::text, replay_fingerprint FROM taskforge.jobs
		WHERE replay_of = $1 AND replay_request_key = $2`, sourceID, key).Scan(&existingID, &existingFingerprint)
	if err == nil {
		if existingFingerprint != fingerprint {
			return queue.Job{}, false, queue.ErrIdempotencyConflict
		}
		job, err := s.Get(ctx, existingID)
		if err != nil {
			return queue.Job{}, false, fmt.Errorf("read replayed job: %w", err)
		}
		return job, false, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return queue.Job{}, false, fmt.Errorf("find existing replay: %w", err)
	}
	var exists bool
	err = s.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM taskforge.jobs WHERE id = $1)`, sourceID).Scan(&exists)
	if err != nil {
		return queue.Job{}, false, fmt.Errorf("check replay source: %w", err)
	}
	if !exists {
		return queue.Job{}, false, queue.ErrNotFound
	}
	return queue.Job{}, false, queue.ErrInvalidTransition
}
