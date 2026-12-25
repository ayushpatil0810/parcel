package postgres

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"taskforge/internal/queue"
)

// ListAttempts returns ascending attempt history and a cursor when another page exists.
func (s *Store) ListAttempts(ctx context.Context, id string, after, limit int) ([]queue.Attempt, *int, error) {
	jobID, err := parseID(id, "job id")
	if err != nil {
		return nil, nil, err
	}
	limit, err = queue.PageSize(limit)
	if err != nil {
		return nil, nil, err
	}
	if after < 0 || after > 25 {
		return nil, nil, fmt.Errorf("%w: invalid attempt cursor", queue.ErrInvalid)
	}
	ctx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()

	var found bool
	err = s.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM taskforge.jobs WHERE id = $1)`, jobID).Scan(&found)
	if err != nil {
		return nil, nil, databaseError("check attempt history job", err)
	}
	if !found {
		return nil, nil, queue.ErrNotFound
	}
	rows, err := s.pool.Query(ctx, `SELECT job_id::text, attempt_number, worker_id::text, started_at, finished_at, outcome, error_summary
		FROM taskforge.job_attempts WHERE job_id = $1 AND attempt_number > $2 ORDER BY attempt_number LIMIT $3`,
		jobID, after, limit+1)
	if err != nil {
		return nil, nil, databaseError("query attempt history", err)
	}
	attempts, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (queue.Attempt, error) {
		var a queue.Attempt
		err := row.Scan(&a.JobID, &a.Number, &a.Owner.WorkerID, &a.StartedAt, &a.FinishedAt, &a.Outcome, &a.Error)
		a.StartedAt = a.StartedAt.UTC()
		a.FinishedAt = optionalUTC(a.FinishedAt)
		return a, err
	})
	if err != nil {
		return nil, nil, databaseError("read attempt history", err)
	}
	if len(attempts) > limit {
		next := attempts[limit-1].Number
		return attempts[:limit:limit], &next, nil
	}
	return attempts, nil, nil
}

// ListQueues summarizes jobs for a bounded page of queue names.
func (s *Store) ListQueues(ctx context.Context, after string, limit int) ([]queue.QueueStats, *string, error) {
	limit, err := queue.PageSize(limit)
	if err != nil {
		return nil, nil, err
	}
	if after != "" && !queue.ValidName(after) {
		return nil, nil, fmt.Errorf("%w: invalid queue cursor", queue.ErrInvalid)
	}
	ctx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()

	rows, err := s.pool.Query(ctx, `WITH names AS MATERIALIZED (
			SELECT DISTINCT queue FROM taskforge.jobs WHERE queue > $1 ORDER BY queue LIMIT $2
		)
		SELECT n.queue, count(*) FILTER (WHERE j.status = 'pending'),
			count(*) FILTER (WHERE j.status = 'pending' AND j.run_at <= statement_timestamp()),
			count(*) FILTER (WHERE j.status = 'running'),
			count(*) FILTER (WHERE j.status = 'succeeded'),
			count(*) FILTER (WHERE j.status = 'dead_letter'),
			count(*) FILTER (WHERE j.status = 'cancelled'),
			COALESCE(EXTRACT(epoch FROM (statement_timestamp() - min(j.run_at) FILTER (
				WHERE j.status = 'pending' AND j.run_at <= statement_timestamp()))), 0)::double precision
		FROM names n JOIN taskforge.jobs j ON j.queue = n.queue GROUP BY n.queue ORDER BY n.queue`, after, limit+1)
	if err != nil {
		return nil, nil, databaseError("query queue counts", err)
	}
	stats, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (queue.QueueStats, error) {
		var q queue.QueueStats
		err := row.Scan(&q.Name, &q.Pending, &q.DuePending, &q.Running, &q.Succeeded, &q.DeadLetter,
			&q.Cancelled, &q.OldestDueJobAgeSeconds)
		return q, err
	})
	if err != nil {
		return nil, nil, databaseError("read queue counts", err)
	}
	if len(stats) > limit {
		next := stats[limit-1].Name
		return stats[:limit:limit], &next, nil
	}
	return stats, nil, nil
}

// ListWorkers returns newest-first process registrations and their current liveness.
func (s *Store) ListWorkers(ctx context.Context, before *queue.TimeCursor, limit int, staleAfter time.Duration) ([]queue.WorkerInfo, *queue.TimeCursor, error) {
	limit, err := queue.PageSize(limit)
	if err != nil {
		return nil, nil, err
	}
	var beforeTime *time.Time
	var beforeID pgtype.UUID
	if before != nil {
		beforeTime = &before.Time
		beforeID, err = parseID(before.ID, "cursor worker id")
		if err != nil {
			return nil, nil, err
		}
	}
	ctx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()

	stale := pgtype.Interval{Microseconds: staleAfter.Microseconds(), Valid: true}
	rows, err := s.pool.Query(ctx, `SELECT id::text, queues, concurrency, started_at, last_seen_at,
			last_seen_at > statement_timestamp() - $3::interval
		FROM taskforge.workers WHERE ($1::timestamptz IS NULL OR (started_at, id) < ($1, $2))
		ORDER BY started_at DESC, id DESC LIMIT $4`, beforeTime, beforeID, stale, limit+1)
	if err != nil {
		return nil, nil, databaseError("query workers", err)
	}
	workers, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (queue.WorkerInfo, error) {
		var w queue.WorkerInfo
		err := row.Scan(&w.ID, &w.Queues, &w.Concurrency, &w.StartedAt, &w.LastSeenAt, &w.Alive)
		w.StartedAt = w.StartedAt.UTC()
		w.LastSeenAt = w.LastSeenAt.UTC()
		return w, err
	})
	if err != nil {
		return nil, nil, databaseError("read workers", err)
	}
	if len(workers) > limit {
		last := workers[limit-1]
		return workers[:limit:limit], &queue.TimeCursor{Time: last.StartedAt, ID: last.ID}, nil
	}
	return workers, nil, nil
}
