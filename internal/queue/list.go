package queue

import (
	"fmt"
	"time"
)

const (
	DefaultPageSize = 50
	MaxPageSize     = 100
)

// TimeCursor identifies the last record in a newest-first page.
type TimeCursor struct {
	Time time.Time
	ID   string
}

// JobFilter specifies optional job list filters and a bounded page.
type JobFilter struct {
	Queue  string
	Type   string
	Status Status
	Limit  int
	Before *TimeCursor
}

// PageSize validates the job filter and applies the default limit.
func (f JobFilter) PageSize() (int, error) {
	switch {
	case f.Queue != "" && !ValidName(f.Queue):
		return 0, fmt.Errorf("%w: queue must be a valid name", ErrInvalid)
	case f.Type != "" && !ValidName(f.Type):
		return 0, fmt.Errorf("%w: type must be a valid name", ErrInvalid)
	case f.Status != "" && !f.Status.Valid():
		return 0, fmt.Errorf("%w: invalid status filter", ErrInvalid)
	case f.Before != nil && f.Before.Time.IsZero():
		return 0, fmt.Errorf("%w: missing cursor timestamp", ErrInvalid)
	}
	return PageSize(f.Limit)
}

// PageSize applies a default and limits the number of rows returned.
func PageSize(limit int) (int, error) {
	switch {
	case limit < 0 || limit > MaxPageSize:
		return 0, fmt.Errorf("%w: limit must be between 1 and %d", ErrInvalid, MaxPageSize)
	case limit == 0:
		return DefaultPageSize, nil
	default:
		return limit, nil
	}
}

// QueueStats identifies a queue and the sizes and age of its job populations.
type QueueStats struct {
	Name                   string
	Pending                int64
	DuePending             int64
	Running                int64
	Succeeded              int64
	DeadLetter             int64
	Cancelled              int64
	OldestDueJobAgeSeconds float64
}

// Backlog contains database-wide counts for one metrics refresh.
type Backlog struct {
	Counts              map[Status]int64
	OldestDueAgeSeconds float64
}

// WorkerInfo describes a process registration and its derived liveness.
type WorkerInfo struct {
	ID          string
	Queues      []string
	Concurrency int
	StartedAt   time.Time
	LastSeenAt  time.Time
	Alive       bool
}
