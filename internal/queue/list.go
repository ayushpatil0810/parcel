package queue

import (
	"fmt"
	"time"
)

const (
	DefaultPageSize = 50
	MaxPageSize     = 100
)

// JobCursor identifies the last job returned by a newest-first listing.
type JobCursor struct {
	CreatedAt time.Time
	ID        string
}

// JobFilter specifies optional job list filters and a bounded page.
type JobFilter struct {
	Queue  string
	Type   string
	Status Status
	Limit  int
	Before *JobCursor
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
	case f.Before != nil && f.Before.CreatedAt.IsZero():
		return 0, fmt.Errorf("%w: missing cursor timestamp", ErrInvalid)
	case f.Limit < 0 || f.Limit > MaxPageSize:
		return 0, fmt.Errorf("%w: limit must be between 1 and %d", ErrInvalid, MaxPageSize)
	case f.Limit == 0:
		return DefaultPageSize, nil
	default:
		return f.Limit, nil
	}
}
