package postgres

import (
	"context"

	"taskforge/internal/queue"
)

// Backlog returns a timed snapshot for the API metrics refresher.
func (s *Store) Backlog(ctx context.Context) (queue.Backlog, error) {
	ctx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()
	rows, err := s.pool.Query(ctx, `SELECT status, count(*),
		COALESCE(EXTRACT(epoch FROM (statement_timestamp() - min(run_at) FILTER (
			WHERE status = 'pending' AND run_at <= statement_timestamp()))), 0)::double precision
		FROM taskforge.jobs GROUP BY status`)
	if err != nil {
		return queue.Backlog{}, databaseError("query queue backlog", err)
	}
	defer rows.Close()
	result := queue.Backlog{Counts: make(map[queue.Status]int64)}
	for rows.Next() {
		var status queue.Status
		var count int64
		var age float64
		if err := rows.Scan(&status, &count, &age); err != nil {
			return queue.Backlog{}, databaseError("read queue backlog", err)
		}
		result.Counts[status] = count
		result.OldestDueAgeSeconds = max(result.OldestDueAgeSeconds, age)
	}
	if err := rows.Err(); err != nil {
		return queue.Backlog{}, databaseError("read queue backlog", err)
	}
	return result, nil
}
